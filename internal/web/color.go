package web

import (
	"fmt"
	"strconv"
	"strings"
)

// CSSColor turns a lint-ok 0xAARRGGBB literal into rgba(). Anything else is
// transparent — this is display only, not a second allowlist.
func CSSColor(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if len(v) != 10 || !strings.HasPrefix(v, "0x") {
		return "transparent"
	}
	for _, c := range v[2:] {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return "transparent"
		}
	}
	a, _ := strconv.ParseUint(v[2:4], 16, 8)
	r, _ := strconv.ParseUint(v[4:6], 16, 8)
	g, _ := strconv.ParseUint(v[6:8], 16, 8)
	b, _ := strconv.ParseUint(v[8:10], 16, 8)
	return fmt.Sprintf("rgba(%d,%d,%d,%.3f)", r, g, b, float64(a)/255.0)
}
