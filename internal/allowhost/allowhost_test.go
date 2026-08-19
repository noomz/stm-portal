package allowhost

import "testing"

func TestAllowed(t *testing.T) {
	ok := []string{"github.com", "raw.githubusercontent.com", "gitlab.com", "codeberg.org", "GitHub.COM"}
	for _, h := range ok {
		if err := Allowed(h); err != nil {
			t.Errorf("Allowed(%q): %v", h, err)
		}
	}
	bad := []string{
		"", "localhost", "foo.localhost", "evil.example",
		"127.0.0.1", "github.com:443", "github.com.", "-github.com",
		"github..com", "user@github.com",
	}
	for _, h := range bad {
		if err := Allowed(h); err == nil {
			t.Errorf("Allowed(%q): want error", h)
		}
	}
}
