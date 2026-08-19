// Package meta extracts listing fields from a file that already passed stm lint.
// This is not the allowlist. The gate is stm; we only copy known keys for
// swatches / name after that verdict.
package meta

import (
	"bufio"
	"bytes"
	"fmt"
	"regexp"
	"strings"
)

// Required colour keys — same set stm requires. Used for web preview later.
var Required = []string{
	"black", "white", "red", "green", "blue", "yellow", "orange", "magenta",
	"grey", "bg1", "bg2", "bar_bg", "bar_border", "popup_bg", "popup_border",
}

var (
	slugLine = regexp.MustCompile(`^slug\s*=\s*"([a-z0-9][a-z0-9._-]*)"\s*$`)
	nameLine = regexp.MustCompile(`^name\s*=\s*"([^"]*)"\s*$`)
	licLine  = regexp.MustCompile(`^license\s*=\s*"([^"]*)"\s*$`)
	colLine  = regexp.MustCompile(`^([a-z][a-z0-9_]*)\s*=\s*"(0x[0-9a-f]{8})"\s*$`)
)

type Info struct {
	Slug     string
	Name     string
	License  string
	Swatches map[string]string
}

func PeekSlug(b []byte) string {
	s := bufio.NewScanner(bytes.NewReader(b))
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if strings.HasPrefix(line, "#") {
			continue
		}
		if m := slugLine.FindStringSubmatch(line); m != nil {
			return m[1]
		}
	}
	return ""
}

func Extract(b []byte) (Info, error) {
	info := Info{Swatches: map[string]string{}}
	s := bufio.NewScanner(bytes.NewReader(b))
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if m := slugLine.FindStringSubmatch(line); m != nil {
			info.Slug = m[1]
			continue
		}
		if m := nameLine.FindStringSubmatch(line); m != nil {
			info.Name = m[1]
			continue
		}
		if m := licLine.FindStringSubmatch(line); m != nil {
			info.License = m[1]
			continue
		}
		if m := colLine.FindStringSubmatch(line); m != nil {
			info.Swatches[m[1]] = m[2]
		}
	}
	if info.Slug == "" {
		return Info{}, fmt.Errorf("palette has no slug")
	}
	if info.Name == "" {
		info.Name = info.Slug
	}
	return info, nil
}
