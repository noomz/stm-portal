// Package lint shells out to pinned stm. Do not reimplement the allowlist.
package lint

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const DefaultPin = "0.4.0"

var (
	ErrFail = fmt.Errorf("stm lint refused the palette")
	ErrPin  = fmt.Errorf("stm version is not the pinned release")
)

// Runner execs STM_BIN. Pin is STM_PIN_VERSION (default 0.4.0).
type Runner struct {
	Bin string
	Pin string
}

func FromEnv() (*Runner, error) {
	bin := os.Getenv("STM_BIN")
	if bin == "" {
		return nil, fmt.Errorf("STM_BIN is not set (pin stm %s)", DefaultPin)
	}
	pin := os.Getenv("STM_PIN_VERSION")
	if pin == "" {
		pin = DefaultPin
	}
	r := &Runner{Bin: bin, Pin: pin}
	if err := r.CheckPin(context.Background()); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Runner) CheckPin(ctx context.Context) error {
	if r.Bin == "" {
		return fmt.Errorf("stm binary path is empty")
	}
	if r.Pin == "" {
		r.Pin = DefaultPin
	}
	cmd := exec.CommandContext(ctx, r.Bin, "version")
	home := os.Getenv("HOME")
	if home == "" {
		home = os.TempDir()
	}
	cmd.Env = []string{"LC_ALL=C", "PATH=" + os.Getenv("PATH"), "HOME=" + home}
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("stm version: %w", err)
	}
	fields := strings.Fields(string(out))
	if len(fields) < 2 || fields[1] != r.Pin {
		return fmt.Errorf("%w: want %s, got %q", ErrPin, r.Pin, bytes.TrimSpace(out))
	}
	return nil
}

// LintFile runs `stm lint --porcelain <file>`. file must exist.
// Returns the declared slug from porcelain `ok<TAB>slug`.
func (r *Runner) LintFile(ctx context.Context, file string) (string, error) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(abs)
	home := filepath.Join(dir, ".home")
	_ = os.MkdirAll(home, 0o700)

	cmd := exec.CommandContext(ctx, r.Bin, "lint", "--porcelain", abs)
	cmd.Dir = dir
	cmd.Env = []string{
		"LC_ALL=C",
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + home,
		"XDG_CONFIG_HOME=" + filepath.Join(home, "xdg"),
		"TMPDIR=" + dir,
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%w: %s", ErrFail, msg)
	}
	line := strings.TrimSpace(stdout.String())
	const prefix = "ok\t"
	if !strings.HasPrefix(line, prefix) {
		return "", fmt.Errorf("%w: unexpected porcelain %q", ErrFail, line)
	}
	slug := strings.TrimSpace(strings.TrimPrefix(line, prefix))
	if slug == "" {
		return "", fmt.Errorf("%w: empty slug", ErrFail)
	}
	return slug, nil
}

// Linter is the worker surface. Tests may stub it.
type Linter interface {
	LintFile(ctx context.Context, file string) (slug string, err error)
}
