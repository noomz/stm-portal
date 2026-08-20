package web

import "testing"

func TestCSSColor(t *testing.T) {
	got := CSSColor("0xff2e3440")
	if got != "rgba(46,52,64,1.000)" {
		t.Fatalf("opaque: %s", got)
	}
	got = CSSColor("0x002e3440")
	if got != "rgba(46,52,64,0.000)" {
		t.Fatalf("transparent alpha: %s", got)
	}
	if CSSColor("red") != "transparent" || CSSColor("0xGG000000") != "transparent" {
		t.Fatal("garbage must be transparent")
	}
}
