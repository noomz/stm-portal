package auth

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/noomz/stm-portal/internal/store"
)

const (
	CookieName = "stm_portal_session"
	sessionTTL = 30 * 24 * time.Hour
)

func Cookie(token string) *http.Cookie {
	return &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionTTL.Seconds()),
	}
}

func ClearCookie() *http.Cookie {
	return &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		MaxAge:   -1,
	}
}

type GitHub struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string
	HTTP         *http.Client
}

type Service struct {
	Store   *store.Store
	GitHub  *GitHub
	DevAuth bool
}

func (s *Service) Issue(login string) (string, error) {
	tok, err := randomHex(32)
	if err != nil {
		return "", err
	}
	if err := s.Store.PutSession(tok, login, sessionTTL); err != nil {
		return "", err
	}
	return tok, nil
}

func (s *Service) Login(r *http.Request) string {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(strings.ToLower(h), "bearer ") {
		tok := strings.TrimSpace(h[7:])
		if login, ok := s.Store.SessionLogin(tok); ok {
			return login
		}
	}
	if c, err := r.Cookie(CookieName); err == nil && c.Value != "" {
		if login, ok := s.Store.SessionLogin(c.Value); ok {
			return login
		}
	}
	return ""
}

func (s *Service) AuthURL() (string, error) {
	if s.GitHub == nil || s.GitHub.ClientID == "" {
		return "", fmt.Errorf("github oauth is not configured")
	}
	state, err := randomHex(16)
	if err != nil {
		return "", err
	}
	if err := s.Store.PutOAuthState(state); err != nil {
		return "", err
	}
	u, _ := url.Parse("https://github.com/login/oauth/authorize")
	q := u.Query()
	q.Set("client_id", s.GitHub.ClientID)
	q.Set("redirect_uri", s.GitHub.RedirectURL)
	q.Set("scope", "read:user")
	q.Set("state", state)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (s *Service) Exchange(code, state string) (login, token string, err error) {
	if s.GitHub == nil || s.GitHub.ClientID == "" {
		return "", "", fmt.Errorf("github oauth is not configured")
	}
	if !s.Store.TakeOAuthState(state) {
		return "", "", fmt.Errorf("invalid oauth state")
	}
	client := s.GitHub.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	form := url.Values{}
	form.Set("client_id", s.GitHub.ClientID)
	form.Set("client_secret", s.GitHub.ClientSecret)
	form.Set("code", code)
	form.Set("redirect_uri", s.GitHub.RedirectURL)
	req, err := http.NewRequest(http.MethodPost, "https://github.com/login/oauth/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var tok struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	if err := json.Unmarshal(body, &tok); err != nil {
		return "", "", err
	}
	if tok.AccessToken == "" {
		return "", "", fmt.Errorf("github token exchange failed: %s", tok.Error)
	}
	ureq, err := http.NewRequest(http.MethodGet, "https://api.github.com/user", nil)
	if err != nil {
		return "", "", err
	}
	ureq.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	ureq.Header.Set("Accept", "application/vnd.github+json")
	ureq.Header.Set("User-Agent", "stm-portal")
	uresp, err := client.Do(ureq)
	if err != nil {
		return "", "", err
	}
	defer uresp.Body.Close()
	ubody, _ := io.ReadAll(io.LimitReader(uresp.Body, 1<<20))
	var user struct {
		Login string `json:"login"`
	}
	if err := json.Unmarshal(ubody, &user); err != nil || user.Login == "" {
		return "", "", fmt.Errorf("github user lookup failed")
	}
	session, err := s.Issue(user.Login)
	if err != nil {
		return "", "", err
	}
	return user.Login, session, nil
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
