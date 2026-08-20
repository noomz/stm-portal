package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/noomz/stm-portal/internal/auth"
	"github.com/noomz/stm-portal/internal/fetch"
	"github.com/noomz/stm-portal/internal/lint"
	"github.com/noomz/stm-portal/internal/meta"
	"github.com/noomz/stm-portal/internal/sourceurl"
	"github.com/noomz/stm-portal/internal/store"
	"github.com/noomz/stm-portal/internal/web"
)

type API struct {
	Store *store.Store
	Fetch fetch.Fetcher
	Lint  lint.Linter
	Auth  *auth.Service
	Stale time.Duration
	Now   func() time.Time
}

func New(st *store.Store, f fetch.Fetcher, l lint.Linter, a *auth.Service, stale time.Duration) *API {
	if stale <= 0 {
		stale = 24 * time.Hour
	}
	return &API{Store: st, Fetch: f, Lint: l, Auth: a, Stale: stale, Now: time.Now}
}

func (a *API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.healthz)
	mux.HandleFunc("GET /v1/themes", a.listThemes)
	mux.HandleFunc("POST /v1/themes", a.postTheme)
	mux.HandleFunc("GET /v1/themes/{slug}", a.getTheme)
	mux.HandleFunc("GET /v1/themes/{slug}/preview", a.previewTheme)
	mux.HandleFunc("POST /v1/themes/{slug}/relint", a.postRelint)
	mux.HandleFunc("POST /v1/stats/install", a.postInstall)
	mux.HandleFunc("GET /v1/auth/github", a.authGitHub)
	mux.HandleFunc("GET /v1/auth/github/callback", a.authCallback)
	mux.HandleFunc("POST /v1/auth/dev", a.authDev)
	mux.HandleFunc("POST /v1/themes/{slug}/vote", a.postVote)
	web.New(a.Store, a.Auth, a.Submit).Register(mux)
	return mux
}

type listItem struct {
	Slug      string  `json:"slug"`
	Name      string  `json:"name"`
	Author    string  `json:"author"`
	SourceURL string  `json:"source_url"`
	Rating    float64 `json:"rating"`
	Installs  int     `json:"installs"`
}

type getItem struct {
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	SourceURL string `json:"source_url"`
	Ref       string `json:"ref"`
	SHA256    string `json:"sha256"`
	Broken    bool   `json:"broken"`
}

func (a *API) healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok\n"))
}

func (a *API) listThemes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	list, err := a.Store.List(q)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]listItem, 0, len(list))
	for _, t := range list {
		out = append(out, listItem{
			Slug: t.Slug, Name: t.Name, Author: t.Author,
			SourceURL: t.SourceURL, Rating: t.Rating, Installs: t.Installs,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) getTheme(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	t, err := a.Store.Get(slug)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "theme not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if a.Stale > 0 && a.Now().UTC().Sub(t.UpdatedAt) >= a.Stale {
		_ = a.relint(r.Context(), t) // broken=true on failure; GET still returns the author URL
		if fresh, err := a.Store.Get(slug); err == nil {
			t = fresh
		}
	}
	writeJSON(w, http.StatusOK, getItem{
		Slug: t.Slug, Name: t.Name, SourceURL: t.SourceURL,
		Ref: t.Ref, SHA256: t.SHA256, Broken: t.Broken,
	})
}

func (a *API) previewTheme(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	t, err := a.Store.Get(slug)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "theme not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"slug":     t.Slug,
		"name":     t.Name,
		"swatches": t.Swatches,
		"broken":   t.Broken,
	})
}

func (a *API) postRelint(w http.ResponseWriter, r *http.Request) {
	if a.Auth.Login(r) == "" {
		writeErr(w, http.StatusUnauthorized, "github oauth required")
		return
	}
	slug := r.PathValue("slug")
	if err := a.Relint(r.Context(), slug); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "theme not found")
			return
		}
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	fresh, _ := a.Store.Get(slug)
	writeJSON(w, http.StatusOK, getItem{
		Slug: fresh.Slug, Name: fresh.Name, SourceURL: fresh.SourceURL,
		Ref: fresh.Ref, SHA256: fresh.SHA256, Broken: fresh.Broken,
	})
}

func (a *API) postTheme(w http.ResponseWriter, r *http.Request) {
	login := a.Auth.Login(r)
	if login == "" {
		writeErr(w, http.StatusUnauthorized, "github oauth required")
		return
	}
	var req struct {
		SourceURL string `json:"source_url"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	row, err := a.Submit(r.Context(), login, req.SourceURL)
	if err != nil {
		code := http.StatusUnprocessableEntity
		if errors.Is(err, store.ErrSlugTaken) {
			code = http.StatusConflict
		} else if _, ok := err.(*badURL); ok {
			code = http.StatusBadRequest
		}
		writeErr(w, code, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, getItem{
		Slug: row.Slug, Name: row.Name, SourceURL: row.SourceURL,
		Ref: row.Ref, SHA256: row.SHA256, Broken: false,
	})
}

type badURL struct{ msg string }

func (e *badURL) Error() string { return e.msg }

// Submit fetches source_url, runs pinned stm lint, and upserts a listing.
func (a *API) Submit(ctx context.Context, login, sourceURL string) (store.Theme, error) {
	parsed, err := sourceurl.Parse(sourceURL)
	if err != nil {
		return store.Theme{}, &badURL{msg: err.Error()}
	}
	body, _, err := a.Fetch.Fetch(ctx, parsed.FetchURL)
	if err != nil {
		return store.Theme{}, fmt.Errorf("fetch failed: %w", err)
	}
	info, err := a.lintBody(ctx, body)
	if err != nil {
		return store.Theme{}, err
	}
	sum := sha256.Sum256(body)
	row := store.Theme{
		Slug:      info.Slug,
		Name:      info.Name,
		Author:    login,
		License:   info.License,
		SourceURL: parsed.AuthorURL,
		Ref:       parsed.Ref,
		SHA256:    hex.EncodeToString(sum[:]),
		Swatches:  info.Swatches,
		TOMLCache: append([]byte(nil), body...),
		Broken:    false,
		UpdatedAt: a.Now().UTC(),
	}
	if err := a.Store.Upsert(row); err != nil {
		return store.Theme{}, err
	}
	return row, nil
}

func (a *API) postVote(w http.ResponseWriter, r *http.Request) {
	login := a.Auth.Login(r)
	if login == "" {
		writeErr(w, http.StatusUnauthorized, "github oauth required")
		return
	}
	var req struct {
		Value int `json:"value"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	slug := r.PathValue("slug")
	rating, count, err := a.Store.PutVote(slug, login, req.Value)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "theme not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"slug": slug, "rating": rating, "votes": count})
}

func (a *API) postInstall(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Slug string `json:"slug"`
	}
	if err := readJSON(r, &req); err != nil || strings.TrimSpace(req.Slug) == "" {
		writeErr(w, http.StatusBadRequest, "slug is required")
		return
	}
	n, err := a.Store.IncInstalls(req.Slug)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "theme not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"slug": req.Slug, "installs": n})
}

func (a *API) authGitHub(w http.ResponseWriter, r *http.Request) {
	u, err := a.Auth.AuthURL()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	http.Redirect(w, r, u, http.StatusFound)
}

func (a *API) authCallback(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	login, token, err := a.Auth.Exchange(code, state)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, err.Error())
		return
	}
	http.SetCookie(w, auth.Cookie(token))
	if strings.Contains(r.Header.Get("Accept"), "text/html") && r.URL.Query().Get("format") != "json" {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token, "login": login})
}

func (a *API) authDev(w http.ResponseWriter, r *http.Request) {
	if a.Auth == nil || !a.Auth.DevAuth {
		writeErr(w, http.StatusNotFound, "dev auth is disabled")
		return
	}
	var req struct {
		Login string `json:"login"`
	}
	if err := readJSON(r, &req); err != nil || strings.TrimSpace(req.Login) == "" {
		writeErr(w, http.StatusBadRequest, "login is required")
		return
	}
	token, err := a.Auth.Issue(req.Login)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	http.SetCookie(w, auth.Cookie(token))
	writeJSON(w, http.StatusOK, map[string]string{"token": token, "login": req.Login})
}

func (a *API) lintBody(ctx context.Context, body []byte) (meta.Info, error) {
	if len(body) > fetch.MaxBytes {
		return meta.Info{}, fmt.Errorf("%w: too large", lint.ErrFail)
	}
	dir, err := os.MkdirTemp("", "stm-portal-lint-*")
	if err != nil {
		return meta.Info{}, err
	}
	defer os.RemoveAll(dir)

	slug := meta.PeekSlug(body)
	if slug == "" {
		slug = "invalid"
	}
	path := filepath.Join(dir, slug+".toml")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		return meta.Info{}, err
	}
	got, err := a.Lint.LintFile(ctx, path)
	if err != nil {
		return meta.Info{}, err
	}
	info, err := meta.Extract(body)
	if err != nil {
		return meta.Info{}, err
	}
	if info.Slug != got {
		return meta.Info{}, fmt.Errorf("%w: slug mismatch %s vs %s", lint.ErrFail, info.Slug, got)
	}
	return info, nil
}

// Relint fetches the author's source_url and runs pinned stm lint.
// Failure sets broken=true and leaves source_url untouched.
func (a *API) Relint(ctx context.Context, slug string) error {
	t, err := a.Store.Get(slug)
	if err != nil {
		return err
	}
	return a.relint(ctx, t)
}

func (a *API) relint(ctx context.Context, t store.Theme) error {
	parsed, err := sourceurl.Parse(t.SourceURL)
	if err != nil {
		_ = a.Store.MarkBroken(t.Slug, a.Now().UTC())
		return err
	}
	body, _, err := a.Fetch.Fetch(ctx, parsed.FetchURL)
	if err != nil {
		_ = a.Store.MarkBroken(t.Slug, a.Now().UTC())
		return err
	}
	info, err := a.lintBody(ctx, body)
	if err != nil {
		_ = a.Store.MarkBroken(t.Slug, a.Now().UTC())
		return err
	}
	if info.Slug != t.Slug {
		_ = a.Store.MarkBroken(t.Slug, a.Now().UTC())
		return fmt.Errorf("upstream slug changed to %s", info.Slug)
	}
	sum := sha256.Sum256(body)
	row := t
	row.Name = info.Name
	row.License = info.License
	row.Ref = parsed.Ref
	row.SHA256 = hex.EncodeToString(sum[:])
	row.Swatches = info.Swatches
	row.TOMLCache = append([]byte(nil), body...)
	row.Broken = false
	row.UpdatedAt = a.Now().UTC()
	return a.Store.Upsert(row)
}

func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	return dec.Decode(v)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
