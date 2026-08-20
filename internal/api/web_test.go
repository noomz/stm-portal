package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/noomz/stm-portal/internal/fetch"
)

func TestIndexRendersStoredSwatchesAndSearch(t *testing.T) {
	srv, tok := start(t, fetch.Map{nordURL: readTD(t, "good/nord.toml")})
	_ = do(t, srv, http.MethodPost, "/v1/themes", tok, map[string]string{"source_url": nordURL})

	home := do(t, srv, http.MethodGet, "/", "", nil)
	if home.StatusCode != 200 || !strings.Contains(home.Header, "text/html") {
		t.Fatalf("index: %d %s", home.StatusCode, home.Header)
	}
	if !strings.Contains(home.Body, "Nord") || !strings.Contains(home.Body, "rgba(46,52,64") {
		t.Fatalf("expected name and stored swatch CSS, got %s", home.Body)
	}
	if strings.Contains(home.Body, "[colors]") || strings.Contains(home.Body, "download the theme") {
		t.Fatal("index must not serve palette bytes or a portal download")
	}

	hit := do(t, srv, http.MethodGet, "/?q=nord", "", nil)
	miss := do(t, srv, http.MethodGet, "/?q=dracula", "", nil)
	if !strings.Contains(hit.Body, "Nord") {
		t.Fatalf("q=nord: %s", hit.Body)
	}
	if strings.Contains(miss.Body, "href=\"/themes/nord\"") {
		t.Fatalf("q=dracula should be empty: %s", miss.Body)
	}
}

func TestThemePageCopyIsNotAnInstall(t *testing.T) {
	srv, tok := start(t, fetch.Map{nordURL: readTD(t, "good/nord.toml")})
	_ = do(t, srv, http.MethodPost, "/v1/themes", tok, map[string]string{"source_url": nordURL})
	page := do(t, srv, http.MethodGet, "/themes/nord", "", nil)
	if !strings.Contains(page.Body, "stm install nord") {
		t.Fatalf("missing install command: %s", page.Body)
	}
	if !strings.Contains(page.Body, nordURL) {
		t.Fatal("must show author source_url")
	}
	if strings.Contains(strings.ToLower(page.Body), "download.toml") {
		t.Fatal("must not offer a portal-hosted file download")
	}
	list := do(t, srv, http.MethodGet, "/v1/themes", "", nil)
	var items []listItem
	mustJSON(t, list.Body, &items)
	if items[0].Installs != 0 {
		t.Fatalf("page view incremented installs: %d", items[0].Installs)
	}
}

func TestBrokenBannerOnThemePage(t *testing.T) {
	m := fetch.Map{nordURL: readTD(t, "good/nord.toml")}
	srv, tok, api := startAPI(t, m)
	_ = do(t, srv, http.MethodPost, "/v1/themes", tok, map[string]string{"source_url": nordURL})
	m[nordURL] = readTD(t, "bad/shebang.toml")
	_ = api.Relint(context.Background(), "nord")
	page := do(t, srv, http.MethodGet, "/themes/nord", "", nil)
	if !strings.Contains(page.Body, "not installable via slug") {
		t.Fatalf("missing broken banner: %s", page.Body)
	}
	if !strings.Contains(page.Body, nordURL) {
		t.Fatal("broken page must still show author URL")
	}
	if strings.Contains(page.Body, `data-copy="stm install nord"`) {
		t.Fatal("broken listing must not offer copy-install as primary")
	}
}

func TestVoteRequiresLoginAndOnePerUser(t *testing.T) {
	srv, tok, api := startAPI(t, fetch.Map{nordURL: readTD(t, "good/nord.toml")})
	_ = do(t, srv, http.MethodPost, "/v1/themes", tok, map[string]string{"source_url": nordURL})

	anon := do(t, srv, http.MethodPost, "/v1/themes/nord/vote", "", map[string]int{"value": 5})
	if anon.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anon vote %d", anon.StatusCode)
	}

	res := do(t, srv, http.MethodPost, "/v1/themes/nord/vote", tok, map[string]int{"value": 5})
	if res.StatusCode != 200 {
		t.Fatalf("vote: %d %s", res.StatusCode, res.Body)
	}
	res = do(t, srv, http.MethodPost, "/v1/themes/nord/vote", tok, map[string]int{"value": 3})
	if res.StatusCode != 200 {
		t.Fatal(res.Body)
	}
	list := do(t, srv, http.MethodGet, "/v1/themes", "", nil)
	var items []listItem
	mustJSON(t, list.Body, &items)
	if items[0].Rating != 3 {
		t.Fatalf("same user should replace vote, rating=%v", items[0].Rating)
	}

	bob, err := api.Auth.Issue("bob")
	if err != nil {
		t.Fatal(err)
	}
	_ = do(t, srv, http.MethodPost, "/v1/themes/nord/vote", bob, map[string]int{"value": 1})
	list = do(t, srv, http.MethodGet, "/v1/themes", "", nil)
	mustJSON(t, list.Body, &items)
	if items[0].Rating != 2 {
		t.Fatalf("avg(3,1)=2, got %v", items[0].Rating)
	}
}

func TestSubmitFormShowsLintFailure(t *testing.T) {
	srv, tok := start(t, fetch.Map{evilURL: readTD(t, "bad/shebang.toml")})
	form := url.Values{"source_url": {evilURL}}
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/submit", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+tok)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status %d", res.StatusCode)
	}
	b, _ := io.ReadAll(res.Body)
	body := string(b)
	if !strings.Contains(body, "stm lint") && !strings.Contains(body, "shebang") && !strings.Contains(body, "refused") {
		t.Fatalf("expected lint failure text: %s", body)
	}
	list := do(t, srv, http.MethodGet, "/v1/themes", "", nil)
	if strings.TrimSpace(list.Body) != "[]" {
		t.Fatalf("listed after form lint fail: %s", list.Body)
	}
}

func TestStaticCSS(t *testing.T) {
	srv, _ := start(t, fetch.Map{})
	res := do(t, srv, http.MethodGet, "/static/app.css", "", nil)
	if res.StatusCode != 200 || !strings.Contains(res.Body, "--copper") {
		t.Fatalf("css: %d %s", res.StatusCode, res.Body[:min(len(res.Body), 80)])
	}
}

func TestFrozenListJSONStillHasNoSwatches(t *testing.T) {
	srv, tok := start(t, fetch.Map{nordURL: readTD(t, "good/nord.toml")})
	_ = do(t, srv, http.MethodPost, "/v1/themes", tok, map[string]string{"source_url": nordURL})
	res := do(t, srv, http.MethodGet, "/v1/themes", "", nil)
	var raw []map[string]any
	if err := json.Unmarshal([]byte(res.Body), &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw) != 1 {
		t.Fatal(res.Body)
	}
	for _, k := range []string{"slug", "name", "author", "source_url", "rating", "installs"} {
		if _, ok := raw[0][k]; !ok {
			t.Errorf("missing %s", k)
		}
	}
	if _, ok := raw[0]["swatches"]; ok {
		t.Fatal("frozen list must not grow swatches")
	}
}

func TestHTMLVoteDoesNotNeedJSON(t *testing.T) {
	srv, tok := start(t, fetch.Map{nordURL: readTD(t, "good/nord.toml")})
	_ = do(t, srv, http.MethodPost, "/v1/themes", tok, map[string]string{"source_url": nordURL})
	form := url.Values{"value": {"5"}}
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/themes/nord/vote", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+tok)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("status %d", res.StatusCode)
	}
	list := do(t, srv, http.MethodGet, "/v1/themes", "", nil)
	var items []listItem
	mustJSON(t, list.Body, &items)
	if items[0].Rating != 5 {
		t.Fatalf("rating %v", items[0].Rating)
	}
}
