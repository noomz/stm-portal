package lint

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestPinAndLintNord(t *testing.T) {
	r := runner(t)
	src := filepath.Join("..", "..", "testdata", "good", "nord.toml")
	dir := t.TempDir()
	dst := filepath.Join(dir, "nord.toml")
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0o600); err != nil {
		t.Fatal(err)
	}
	slug, err := r.LintFile(context.Background(), dst)
	if err != nil {
		t.Fatal(err)
	}
	if slug != "nord" {
		t.Fatalf("slug %q", slug)
	}
}

func TestLintShebangRefused(t *testing.T) {
	r := runner(t)
	src := filepath.Join("..", "..", "testdata", "bad", "shebang.toml")
	dir := t.TempDir()
	dst := filepath.Join(dir, "shebang.toml")
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = r.LintFile(context.Background(), dst)
	if err == nil {
		t.Fatal("want lint failure")
	}
}

func TestPinMismatch(t *testing.T) {
	r := runner(t)
	r.Pin = "9.9.9"
	if err := r.CheckPin(context.Background()); err == nil {
		t.Fatal("want pin mismatch")
	}
}

func runner(t *testing.T) *Runner {
	t.Helper()
	r, err := FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	return r
}
