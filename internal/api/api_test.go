package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/noomz/stm-portal/internal/auth"
	"github.com/noomz/stm-portal/internal/fetch"
	"github.com/noomz/stm-portal/internal/lint"
	"github.com/noomz/stm-portal/internal/store"
)

const (
	nordURL = "https://raw.githubusercontent.com/alice/themes/main/nord.toml"
	evilURL = "https://raw.githubusercontent.com/alice/themes/main/shebang.toml"
	pwnURL  = "https://raw.githubusercontent.com/alice/themes/main/cmd-injection.toml"
)

func TestSubmitLintOK(t *testing.T) {
	srv, tok := start(t, fetch.Map{
		nordURL: readTD(t, "good/nord.toml"),
	})
	res := do(t, srv, http.MethodPost, "/v1/themes", tok, map[string]string{"source_url": nordURL})
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("status %d body %s", res.StatusCode, res.Body)
	}
	var got getItem
	mustJSON(t, res.Body, &got)
	if got.Slug != "nord" || got.Broken || got.SourceURL != nordURL || got.SHA256 == "" {
		t.Fatalf("get item: %+v", got)
	}
	if got.Ref != "main" {
		t.Fatalf("ref %q", got.Ref)
	}

	list := do(t, srv, http.MethodGet, "/v1/themes", "", nil)
	var items []listItem
	mustJSON(t, list.Body, &items)
	if len(items) != 1 || items[0].Slug != "nord" || items[0].Author != "alice" || items[0].SourceURL != nordURL {
		t.Fatalf("list: %+v", items)
	}

	prev := do(t, srv, http.MethodGet, "/v1/themes/nord/preview", "", nil)
	var preview struct {
		Swatches map[string]string `json:"swatches"`
	}
	mustJSON(t, prev.Body, &preview)
	if preview.Swatches["black"] != "0xff2e3440" {
		t.Fatalf("swatches: %+v", preview.Swatches)
	}
}

func TestSubmitLintFailNotListed(t *testing.T) {
	srv, tok := start(t, fetch.Map{
		evilURL: readTD(t, "bad/shebang.toml"),
		pwnURL:  readTD(t, "bad/cmd-injection.toml"),
	})
	for _, u := range []string{evilURL, pwnURL} {
		res := do(t, srv, http.MethodPost, "/v1/themes", tok, map[string]string{"source_url": u})
		if res.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("%s: status %d body %s", u, res.StatusCode, res.Body)
		}
	}
	list := do(t, srv, http.MethodGet, "/v1/themes", "", nil)
	if strings.TrimSpace(list.Body) != "[]" {
		t.Fatalf("listed after lint fail: %s", list.Body)
	}
}

func TestGetNeverReturnsPaletteBytes(t *testing.T) {
	srv, tok := start(t, fetch.Map{nordURL: readTD(t, "good/nord.toml")})
	_ = do(t, srv, http.MethodPost, "/v1/themes", tok, map[string]string{"source_url": nordURL})
	res := do(t, srv, http.MethodGet, "/v1/themes/nord", "", nil)
	if strings.Contains(res.Body, "[colors]") || strings.Contains(res.Body, "bar_bg =") {
		t.Fatalf("GET leaked palette bytes: %s", res.Body)
	}
	var raw map[string]any
	mustJSON(t, res.Body, &raw)
	for _, k := range []string{"slug", "name", "source_url", "ref", "sha256", "broken"} {
		if _, ok := raw[k]; !ok {
			t.Errorf("missing field %s", k)
		}
	}
	if _, ok := raw["toml"]; ok {
		t.Fatal("must not include toml")
	}
	if _, ok := raw["swatches"]; ok {
		t.Fatal("frozen GET must not include swatches")
	}
	if raw["source_url"] != nordURL {
		t.Fatalf("source_url drifted: %v", raw["source_url"])
	}
}

func TestRelintFailureSetsBrokenKeepsAuthorURL(t *testing.T) {
	m := fetch.Map{nordURL: readTD(t, "good/nord.toml")}
	srv, tok, api := startAPI(t, m)
	_ = do(t, srv, http.MethodPost, "/v1/themes", tok, map[string]string{"source_url": nordURL})

	m[nordURL] = readTD(t, "bad/shebang.toml")
	if err := api.Relint(context.Background(), "nord"); err == nil {
		t.Fatal("want relint error")
	}
	res := do(t, srv, http.MethodGet, "/v1/themes/nord", "", nil)
	var got getItem
	mustJSON(t, res.Body, &got)
	if !got.Broken {
		t.Fatal("expected broken=true")
	}
	if got.SourceURL != nordURL {
		t.Fatalf("source_url replaced: %s", got.SourceURL)
	}
}

func TestStatsInstallIncrements(t *testing.T) {
	srv, tok := start(t, fetch.Map{nordURL: readTD(t, "good/nord.toml")})
	_ = do(t, srv, http.MethodPost, "/v1/themes", tok, map[string]string{"source_url": nordURL})
	res := do(t, srv, http.MethodPost, "/v1/stats/install", "", map[string]string{"slug": "nord"})
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d %s", res.StatusCode, res.Body)
	}
	res = do(t, srv, http.MethodPost, "/v1/stats/install", "", map[string]string{"slug": "nord"})
	var out struct {
		Slug     string `json:"slug"`
		Installs int    `json:"installs"`
	}
	mustJSON(t, res.Body, &out)
	if out.Slug != "nord" || out.Installs != 2 {
		t.Fatalf("stats: %+v", out)
	}
	missing := do(t, srv, http.MethodPost, "/v1/stats/install", "", map[string]string{"slug": "missing"})
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("missing slug status %d", missing.StatusCode)
	}
}

func TestSearchQuery(t *testing.T) {
	srv, tok := start(t, fetch.Map{nordURL: readTD(t, "good/nord.toml")})
	_ = do(t, srv, http.MethodPost, "/v1/themes", tok, map[string]string{"source_url": nordURL})
	hit := do(t, srv, http.MethodGet, "/v1/themes?q=nord", "", nil)
	miss := do(t, srv, http.MethodGet, "/v1/themes?q=dracula", "", nil)
	if !strings.Contains(hit.Body, `"slug":"nord"`) {
		t.Fatalf("q=nord: %s", hit.Body)
	}
	if strings.TrimSpace(miss.Body) != "[]" {
		t.Fatalf("q=dracula: %s", miss.Body)
	}
}

func TestOnViewStaleRelintSetsBroken(t *testing.T) {
	m := fetch.Map{nordURL: readTD(t, "good/nord.toml")}
	srv, tok, api := startAPI(t, m)
	api.Stale = time.Nanosecond
	_ = do(t, srv, http.MethodPost, "/v1/themes", tok, map[string]string{"source_url": nordURL})
	m[nordURL] = readTD(t, "bad/shebang.toml")
	time.Sleep(2 * time.Millisecond)
	res := do(t, srv, http.MethodGet, "/v1/themes/nord", "", nil)
	var got getItem
	mustJSON(t, res.Body, &got)
	if !got.Broken {
		t.Fatalf("GET stale should mark broken: %s", res.Body)
	}
	if got.SourceURL != nordURL {
		t.Fatalf("source_url: %s", got.SourceURL)
	}
}

func TestUnauthorizedSubmit(t *testing.T) {
	srv, _ := start(t, fetch.Map{})
	res := do(t, srv, http.MethodPost, "/v1/themes", "", map[string]string{"source_url": nordURL})
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d", res.StatusCode)
	}
}

func TestRefuseOffAllowlistNeverFetches(t *testing.T) {
	called := false
	f := spyFetch{fn: func(url string) ([]byte, string, error) {
		called = true
		return nil, "", fetch.ErrNotFound
	}}
	srv, tok, _ := startAPI(t, f)
	res := do(t, srv, http.MethodPost, "/v1/themes", tok, map[string]string{
		"source_url": "https://evil.example/nord.toml",
	})
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("status %d %s", res.StatusCode, res.Body)
	}
	if called {
		t.Fatal("fetch must not run for a refused host")
	}
}

func TestSlugTakenByOtherAuthor(t *testing.T) {
	srv, alice, api := startAPI(t, fetch.Map{nordURL: readTD(t, "good/nord.toml")})
	_ = do(t, srv, http.MethodPost, "/v1/themes", alice, map[string]string{"source_url": nordURL})
	bob, err := api.Auth.Issue("bob")
	if err != nil {
		t.Fatal(err)
	}
	res := do(t, srv, http.MethodPost, "/v1/themes", bob, map[string]string{"source_url": nordURL})
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("status %d %s", res.StatusCode, res.Body)
	}
}

func TestGithubBlobStoredAsAuthorURL(t *testing.T) {
	author := "https://github.com/alice/themes/blob/main/nord.toml"
	fetchURL := "https://raw.githubusercontent.com/alice/themes/main/nord.toml"
	srv, tok := start(t, fetch.Map{fetchURL: readTD(t, "good/nord.toml")})
	res := do(t, srv, http.MethodPost, "/v1/themes", tok, map[string]string{"source_url": author})
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("status %d %s", res.StatusCode, res.Body)
	}
	var got getItem
	mustJSON(t, res.Body, &got)
	if got.SourceURL != author {
		t.Fatalf("stored %s", got.SourceURL)
	}
}

func TestDevAuthDisabled(t *testing.T) {
	st := openStore(t)
	r, err := lint.FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	a := &auth.Service{Store: st, DevAuth: false}
	h := New(st, fetch.Map{}, r, a, 24*time.Hour).Handler()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	res := do(t, srv, http.MethodPost, "/v1/auth/dev", "", map[string]string{"login": "alice"})
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("status %d", res.StatusCode)
	}
}

type httpRes struct {
	StatusCode int
	Body       string
	Header     string
}

func start(t *testing.T, f fetch.Fetcher) (*httptest.Server, string) {
	t.Helper()
	srv, tok, _ := startAPI(t, f)
	return srv, tok
}

func startAPI(t *testing.T, f fetch.Fetcher) (*httptest.Server, string, *API) {
	t.Helper()
	st := openStore(t)
	r, err := lint.FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	a := &auth.Service{Store: st, DevAuth: true}
	api := New(st, f, r, a, 24*time.Hour)
	srv := httptest.NewServer(api.Handler())
	t.Cleanup(srv.Close)
	tok, err := a.Issue("alice")
	if err != nil {
		t.Fatal(err)
	}
	return srv, tok, api
}

func openStore(t *testing.T) *store.Store {
	t.Helper()
	p := filepath.Join(t.TempDir(), "portal.db")
	st, err := store.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func do(t *testing.T, srv *httptest.Server, method, path, token string, body any) httpRes {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, srv.URL+path, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return httpRes{StatusCode: res.StatusCode, Body: string(b), Header: res.Header.Get("Content-Type")}
}

func mustJSON(t *testing.T, raw string, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(raw), v); err != nil {
		t.Fatalf("json %v: %s", err, raw)
	}
}

func readTD(t *testing.T, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", rel))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type spyFetch struct {
	fn func(url string) ([]byte, string, error)
}

func (s spyFetch) Fetch(_ context.Context, url string) ([]byte, string, error) {
	return s.fn(url)
}
