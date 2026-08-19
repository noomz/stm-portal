// Package allowhost matches stm v0.4.0 fetch-host rules.
// The portal has no --allow-host; the four hosts are fixed.
package allowhost

import (
	"fmt"
	"strings"
)

// Allowed reports whether host (no port) is on the stm v0.4.0 install list.
func Allowed(host string) error {
	h := strings.ToLower(host)
	switch {
	case h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost"):
		return fmt.Errorf("host is not allowed: %s", host)
	}
	if strings.Contains(h, ":") {
		return fmt.Errorf("host must not be an IP or contain a port: %s", host)
	}
	for _, r := range h {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '-' {
			continue
		}
		return fmt.Errorf("invalid host: %s", host)
	}
	if strings.HasPrefix(h, "-") || strings.HasSuffix(h, "-") ||
		strings.HasPrefix(h, ".") || strings.HasSuffix(h, ".") ||
		strings.Contains(h, "..") {
		return fmt.Errorf("invalid host: %s", host)
	}
	numeric := true
	for _, r := range h {
		if r != '.' && (r < '0' || r > '9') {
			numeric = false
			break
		}
	}
	if numeric {
		return fmt.Errorf("host must not be a numeric IP: %s", host)
	}
	switch h {
	case "github.com", "raw.githubusercontent.com", "gitlab.com", "codeberg.org":
		return nil
	default:
		return fmt.Errorf("host not allowed: %s", host)
	}
}
