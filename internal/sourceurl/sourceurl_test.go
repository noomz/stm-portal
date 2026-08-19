package sourceurl

import "testing"

func TestParseGitHubBlob(t *testing.T) {
	p, err := Parse("https://github.com/alice/themes/blob/main/palettes/nord.toml")
	if err != nil {
		t.Fatal(err)
	}
	if p.AuthorURL != "https://github.com/alice/themes/blob/main/palettes/nord.toml" {
		t.Fatalf("author URL rewritten: %s", p.AuthorURL)
	}
	want := "https://raw.githubusercontent.com/alice/themes/main/palettes/nord.toml"
	if p.FetchURL != want {
		t.Fatalf("fetch URL: got %s want %s", p.FetchURL, want)
	}
	if p.Ref != "main" {
		t.Fatalf("ref: %s", p.Ref)
	}
}

func TestParseRaw(t *testing.T) {
	u := "https://raw.githubusercontent.com/alice/themes/v1.2.0/nord.toml"
	p, err := Parse(u)
	if err != nil {
		t.Fatal(err)
	}
	if p.FetchURL != u || p.AuthorURL != u {
		t.Fatalf("raw URL should stay: %+v", p)
	}
	if p.Ref != "v1.2.0" {
		t.Fatalf("ref: %s", p.Ref)
	}
}

func TestParseRefuse(t *testing.T) {
	bad := []string{
		"http://github.com/a/b/blob/main/x.toml",
		"file:///tmp/x.toml",
		"https://evil.example/x.toml",
		"https://github.com/a/b/blob/main/../x.toml",
		"https://github.com/a/b/tree/main/x.toml",
		"https://github.com/a/b/blob/main/x.sh",
		"https://user:pass@github.com/a/b/blob/main/x.toml",
		"https://github.com/a/b/blob/main/x.toml;rm",
		"",
	}
	for _, u := range bad {
		if _, err := Parse(u); err == nil {
			t.Errorf("Parse(%q): want error", u)
		}
	}
}
