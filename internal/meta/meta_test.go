package meta

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExtractNord(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "good", "nord.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if PeekSlug(b) != "nord" {
		t.Fatalf("peek slug: %q", PeekSlug(b))
	}
	info, err := Extract(b)
	if err != nil {
		t.Fatal(err)
	}
	if info.Slug != "nord" || info.Name != "Nord" {
		t.Fatalf("meta: %+v", info)
	}
	if info.Swatches["black"] != "0xff2e3440" {
		t.Fatalf("black swatch: %s", info.Swatches["black"])
	}
	for _, k := range Required {
		if info.Swatches[k] == "" {
			t.Errorf("missing swatch %s", k)
		}
	}
}
