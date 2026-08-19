package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/noomz/stm-portal/internal/api"
	"github.com/noomz/stm-portal/internal/auth"
	"github.com/noomz/stm-portal/internal/fetch"
	"github.com/noomz/stm-portal/internal/lint"
	"github.com/noomz/stm-portal/internal/store"
)

const version = "0.1.0"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
		args = args[1:]
	}
	switch cmd {
	case "version", "-V", "--version":
		fmt.Printf("stm-portal %s (stm pin %s)\n", version, lint.DefaultPin)
		return nil
	case "serve":
		return serve()
	case "relint":
		slug := ""
		if len(args) > 0 {
			slug = args[0]
		}
		return relint(slug)
	default:
		return fmt.Errorf("usage: stm-portal serve | relint [slug] | version")
	}
}

func serve() error {
	st, runner, fetcher, a, err := wire()
	if err != nil {
		return err
	}
	defer st.Close()

	stale, err := parseStale(os.Getenv("STM_PORTAL_STALE"))
	if err != nil {
		return err
	}
	h := api.New(st, fetcher, runner, a, stale).Handler()
	addr := os.Getenv("STM_PORTAL_LISTEN")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	fmt.Fprintf(os.Stderr, "stm-portal %s listening on %s (stm %s)\n", version, addr, runner.Pin)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-errc:
		return err
	case <-sig:
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(ctx)
	}
}

func relint(slug string) error {
	st, runner, fetcher, a, err := wire()
	if err != nil {
		return err
	}
	defer st.Close()
	h := api.New(st, fetcher, runner, a, 24*time.Hour)
	ctx := context.Background()
	if slug != "" {
		if err := h.Relint(ctx, slug); err != nil {
			return fmt.Errorf("relint %s: %w", slug, err)
		}
		fmt.Printf("ok\t%s\n", slug)
		return nil
	}
	list, err := st.List("")
	if err != nil {
		return err
	}
	var first error
	for _, t := range list {
		if err := h.Relint(ctx, t.Slug); err != nil {
			fmt.Fprintf(os.Stderr, "relint %s: %v\n", t.Slug, err)
			if first == nil {
				first = err
			}
			continue
		}
		fmt.Printf("ok\t%s\n", t.Slug)
	}
	return first
}

func wire() (*store.Store, *lint.Runner, fetch.Fetcher, *auth.Service, error) {
	runner, err := lint.FromEnv()
	if err != nil {
		return nil, nil, nil, nil, err
	}
	dbPath := os.Getenv("STM_PORTAL_DB")
	if dbPath == "" {
		dbPath = filepath.Join("data", "portal.db")
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, nil, nil, nil, err
	}
	st, err := store.Open(dbPath)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	a := &auth.Service{
		Store:   st,
		DevAuth: os.Getenv("STM_PORTAL_DEV_AUTH") == "1",
	}
	if id := os.Getenv("STM_PORTAL_GITHUB_CLIENT_ID"); id != "" {
		a.GitHub = &auth.GitHub{
			ClientID:     id,
			ClientSecret: os.Getenv("STM_PORTAL_GITHUB_CLIENT_SECRET"),
			RedirectURL:  os.Getenv("STM_PORTAL_GITHUB_REDIRECT_URL"),
		}
	}
	return st, runner, fetch.NewClient(), a, nil
}

func parseStale(s string) (time.Duration, error) {
	if s == "" {
		return 24 * time.Hour, nil
	}
	return time.ParseDuration(s)
}
