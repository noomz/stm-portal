package web

import (
	"context"
	"embed"
	"html/template"
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	"github.com/noomz/stm-portal/internal/auth"
	"github.com/noomz/stm-portal/internal/meta"
	"github.com/noomz/stm-portal/internal/store"
)

//go:embed templates/*.html static/*
var assets embed.FS

type SubmitFunc func(ctx context.Context, login, sourceURL string) (store.Theme, error)

type Site struct {
	Store  *store.Store
	Auth   *auth.Service
	Submit SubmitFunc
	index  *template.Template
	theme  *template.Template
	submit *template.Template
	dev    *template.Template
}

func New(st *store.Store, a *auth.Service, submit SubmitFunc) *Site {
	return &Site{
		Store:  st,
		Auth:   a,
		Submit: submit,
		index:  mustPage("index.html"),
		theme:  mustPage("theme.html"),
		submit: mustPage("submit.html"),
		dev:    mustPage("devlogin.html"),
	}
}

func mustPage(file string) *template.Template {
	return template.Must(template.New("").ParseFS(assets, "templates/layout.html", "templates/"+file))
}

func (s *Site) Register(mux *http.ServeMux) {
	static, err := fs.Sub(assets, "static")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(static))))
	mux.HandleFunc("GET /{$}", s.indexPage)
	mux.HandleFunc("GET /themes/{slug}", s.themePage)
	mux.HandleFunc("POST /themes/{slug}/vote", s.vote)
	mux.HandleFunc("GET /submit", s.submitPage)
	mux.HandleFunc("POST /submit", s.submitPost)
	mux.HandleFunc("GET /login", s.login)
	mux.HandleFunc("GET /logout", s.logout)
	mux.HandleFunc("GET /dev/login", s.devLogin)
	mux.HandleFunc("POST /dev/login", s.devLoginPost)
}

type page struct {
	Title      string
	Login      string
	Query      string
	Themes     []card
	Theme      store.Theme
	Chips      []chip
	Error      string
	SourceURL  string
	VoteCount  int
	MyVote     int
	StarValues []int
}

type card struct {
	store.Theme
	Chips []chip
}

type chip struct {
	Key string
	CSS template.CSS
}

func chipsOf(t store.Theme) []chip {
	out := make([]chip, 0, len(meta.Required))
	for _, k := range meta.Required {
		v := t.Swatches[k]
		out = append(out, chip{Key: k, CSS: template.CSS(CSSColor(v))})
	}
	return out
}

func (s *Site) indexPage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query().Get("q")
	list, err := s.Store.List(q)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	cards := make([]card, 0, len(list))
	for _, t := range list {
		cards = append(cards, card{Theme: t, Chips: chipsOf(t)})
	}
	s.render(w, s.index, page{
		Title:  "Catalog",
		Login:  s.Auth.Login(r),
		Query:  q,
		Themes: cards,
	})
}

func (s *Site) themePage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	t, err := s.Store.Get(slug)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	login := s.Auth.Login(r)
	my, _ := s.Store.VoteOf(slug, login)
	s.render(w, s.theme, page{
		Title:      t.Name,
		Login:      login,
		Theme:      t,
		Chips:      chipsOf(t),
		VoteCount:  s.Store.VoteCount(slug),
		MyVote:     my,
		StarValues: []int{1, 2, 3, 4, 5},
	})
}

func (s *Site) vote(w http.ResponseWriter, r *http.Request) {
	login := s.Auth.Login(r)
	if login == "" {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	slug := r.PathValue("slug")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	n, err := strconv.Atoi(strings.TrimSpace(r.Form.Get("value")))
	if err != nil {
		http.Error(w, store.ErrBadVote.Error(), http.StatusBadRequest)
		return
	}
	if _, _, err := s.Store.PutVote(slug, login, n); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/themes/"+slug, http.StatusSeeOther)
}

func (s *Site) submitPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, s.submit, page{Title: "Submit", Login: s.Auth.Login(r)})
}

func (s *Site) submitPost(w http.ResponseWriter, r *http.Request) {
	login := s.Auth.Login(r)
	if login == "" {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	src := strings.TrimSpace(r.Form.Get("source_url"))
	t, err := s.Submit(r.Context(), login, src)
	if err != nil {
		s.renderStatus(w, s.submit, http.StatusUnprocessableEntity, page{
			Title:     "Submit",
			Login:     login,
			Error:     err.Error(),
			SourceURL: src,
		})
		return
	}
	http.Redirect(w, r, "/themes/"+t.Slug, http.StatusSeeOther)
}

func (s *Site) login(w http.ResponseWriter, r *http.Request) {
	if s.Auth.GitHub != nil && s.Auth.GitHub.ClientID != "" {
		http.Redirect(w, r, "/v1/auth/github", http.StatusFound)
		return
	}
	if s.Auth.DevAuth {
		http.Redirect(w, r, "/dev/login", http.StatusFound)
		return
	}
	http.Error(w, "github oauth is not configured", http.StatusServiceUnavailable)
}

func (s *Site) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.CookieName); err == nil {
		s.Store.DeleteSession(c.Value)
	}
	http.SetCookie(w, auth.ClearCookie())
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Site) devLogin(w http.ResponseWriter, r *http.Request) {
	if s.Auth == nil || !s.Auth.DevAuth {
		http.NotFound(w, r)
		return
	}
	s.render(w, s.dev, page{Title: "Dev login"})
}

func (s *Site) devLoginPost(w http.ResponseWriter, r *http.Request) {
	if s.Auth == nil || !s.Auth.DevAuth {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	login := strings.TrimSpace(r.Form.Get("login"))
	if login == "" {
		http.Error(w, "login is required", http.StatusBadRequest)
		return
	}
	tok, err := s.Auth.Issue(login)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, auth.Cookie(tok))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Site) render(w http.ResponseWriter, tmpl *template.Template, p page) {
	s.renderStatus(w, tmpl, http.StatusOK, p)
}

func (s *Site) renderStatus(w http.ResponseWriter, tmpl *template.Template, status int, p page) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := tmpl.ExecuteTemplate(w, "layout", p); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
