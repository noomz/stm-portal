// Package sourceurl validates an author's HTTPS palette URL and resolves
// the bytes-fetch URL (blob → raw). The stored source_url stays the author's.
package sourceurl

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/noomz/stm-portal/internal/allowhost"
)

const MaxLen = 1024

// Parsed is a validated author URL plus the URL used to GET bytes.
type Parsed struct {
	AuthorURL string // exactly what we store / return
	FetchURL  string // blob/src rewritten to raw
	Ref       string // git ref claimed by the URL, may be empty
	Host      string
}

func Parse(raw string) (*Parsed, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("source_url is required")
	}
	if len(raw) > MaxLen {
		return nil, fmt.Errorf("source_url is too long")
	}
	if strings.ContainsAny(raw, " \t\r\n") {
		return nil, fmt.Errorf("source_url must not contain whitespace")
	}
	if strings.Contains(raw, "..") {
		return nil, fmt.Errorf("source_url may not contain ..")
	}
	if strings.ContainsAny(raw, "`$;|&<>(){}!\\'\"*?~[]#") {
		return nil, fmt.Errorf("source_url contains a metacharacter")
	}
	if !strings.HasPrefix(raw, "https://") {
		return nil, fmt.Errorf("only https is allowed")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid source_url")
	}
	if u.Scheme != "https" || u.User != nil || u.Opaque != "" {
		return nil, fmt.Errorf("source_url must be https without userinfo")
	}
	if u.Port() != "" {
		return nil, fmt.Errorf("source_url must not contain a port")
	}
	host := strings.ToLower(u.Hostname())
	if err := allowhost.Allowed(host); err != nil {
		return nil, err
	}
	path := u.Path
	if path == "" || path == "/" {
		return nil, fmt.Errorf("source_url has no path")
	}
	path = strings.TrimPrefix(path, "/")
	if !strings.HasSuffix(strings.ToLower(path), ".toml") {
		return nil, fmt.Errorf("source_url must be a .toml file")
	}

	out := &Parsed{AuthorURL: raw, FetchURL: raw, Host: host}
	if err := out.resolve(host, path); err != nil {
		return nil, err
	}
	return out, nil
}

func gitName(n, what string) error {
	if n == "" {
		return fmt.Errorf("source_url is missing %s", what)
	}
	if len(n) > 100 {
		return fmt.Errorf("source_url %s is too long", what)
	}
	for i, r := range n {
		ok := (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-'
		if !ok {
			return fmt.Errorf("invalid %s in source_url", what)
		}
		if i == 0 && (r == '-' || r == '.') {
			return fmt.Errorf("invalid %s in source_url", what)
		}
	}
	return nil
}

func gitRef(r string) error {
	if r == "" {
		return fmt.Errorf("source_url is missing a ref")
	}
	if len(r) > 128 {
		return fmt.Errorf("source_url ref is too long")
	}
	for _, c := range r {
		ok := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-'
		if !ok {
			return fmt.Errorf("invalid ref in source_url")
		}
	}
	return nil
}

func (p *Parsed) resolve(host, path string) error {
	parts := strings.Split(path, "/")
	switch host {
	case "github.com":
		if len(parts) < 5 {
			return fmt.Errorf("github URL must be a blob or raw path")
		}
		owner, repo, kind := parts[0], parts[1], parts[2]
		if err := gitName(owner, "owner"); err != nil {
			return err
		}
		if err := gitName(repo, "repo"); err != nil {
			return err
		}
		if kind != "blob" && kind != "raw" {
			return fmt.Errorf("github URL must be a blob or raw path")
		}
		ref := parts[3]
		rest := strings.Join(parts[4:], "/")
		if err := gitRef(ref); err != nil {
			return err
		}
		p.Ref = ref
		p.FetchURL = "https://raw.githubusercontent.com/" + owner + "/" + repo + "/" + ref + "/" + rest
		return nil
	case "raw.githubusercontent.com":
		if len(parts) < 4 {
			return fmt.Errorf("raw.githubusercontent.com URL is missing owner/repo/ref/path")
		}
		if err := gitName(parts[0], "owner"); err != nil {
			return err
		}
		if err := gitName(parts[1], "repo"); err != nil {
			return err
		}
		if err := gitRef(parts[2]); err != nil {
			return err
		}
		p.Ref = parts[2]
		p.FetchURL = "https://raw.githubusercontent.com/" + path
		return nil
	case "gitlab.com":
		if len(parts) < 7 || parts[2] != "-" || (parts[3] != "blob" && parts[3] != "raw") {
			return fmt.Errorf("gitlab URL must contain /-/blob/ or /-/raw/")
		}
		if err := gitName(parts[0], "owner"); err != nil {
			return err
		}
		if err := gitName(parts[1], "repo"); err != nil {
			return err
		}
		ref := parts[4]
		rest := strings.Join(parts[5:], "/")
		if err := gitRef(ref); err != nil {
			return err
		}
		p.Ref = ref
		p.FetchURL = "https://gitlab.com/" + parts[0] + "/" + parts[1] + "/-/raw/" + ref + "/" + rest
		return nil
	case "codeberg.org":
		if len(parts) < 6 || (parts[2] != "src" && parts[2] != "raw") {
			return fmt.Errorf("codeberg URL must be a src or raw path")
		}
		if err := gitName(parts[0], "owner"); err != nil {
			return err
		}
		if err := gitName(parts[1], "repo"); err != nil {
			return err
		}
		kind := parts[3]
		if kind != "branch" && kind != "tag" && kind != "commit" {
			return fmt.Errorf("codeberg URL kind must be branch, tag, or commit")
		}
		ref := parts[4]
		rest := strings.Join(parts[5:], "/")
		if err := gitRef(ref); err != nil {
			return err
		}
		p.Ref = ref
		p.FetchURL = "https://codeberg.org/" + parts[0] + "/" + parts[1] + "/raw/" + kind + "/" + ref + "/" + rest
		return nil
	default:
		return fmt.Errorf("host not allowed: %s", host)
	}
}
