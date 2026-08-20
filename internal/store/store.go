package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("theme not found")
var ErrSlugTaken = errors.New("slug is already listed by another author")
var ErrBadVote = errors.New("vote must be an integer 1–5")

type Theme struct {
	Slug      string
	Name      string
	Author    string
	License   string
	SourceURL string
	Ref       string
	SHA256    string
	Swatches  map[string]string
	TOMLCache []byte
	Installs  int
	Rating    float64
	VoteCount int
	Broken    bool
	UpdatedAt time.Time
	CreatedAt time.Time
}

type Store struct {
	mu sync.Mutex
	db *sql.DB
}

func Open(path string) (*Store, error) {
	dsn := path
	if !strings.Contains(path, "mode=") {
		if filepath.IsAbs(path) {
			dsn = "file://" + path + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
		} else {
			dsn = "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
		}
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS themes (
  slug TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  author TEXT NOT NULL,
  license TEXT NOT NULL DEFAULT '',
  source_url TEXT NOT NULL,
  ref TEXT NOT NULL DEFAULT '',
  sha256 TEXT NOT NULL DEFAULT '',
  swatches TEXT NOT NULL DEFAULT '{}',
  toml_cache BLOB,
  installs INTEGER NOT NULL DEFAULT 0,
  rating REAL NOT NULL DEFAULT 0,
  broken INTEGER NOT NULL DEFAULT 0,
  updated_at TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions (
  token TEXT PRIMARY KEY,
  login TEXT NOT NULL,
  created_at TEXT NOT NULL,
  expires_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS oauth_states (
  state TEXT PRIMARY KEY,
  created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS votes (
  slug TEXT NOT NULL,
  login TEXT NOT NULL,
  value INTEGER NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (slug, login)
);
`)
	return err
}

func (s *Store) Get(slug string) (Theme, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row := s.db.QueryRow(`SELECT slug, name, author, license, source_url, ref, sha256, swatches, toml_cache, installs, rating, broken, updated_at, created_at FROM themes WHERE slug = ?`, slug)
	t, err := scanTheme(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Theme{}, ErrNotFound
	}
	return t, err
}

func (s *Store) List(q string) ([]Theme, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	q = strings.ToLower(strings.TrimSpace(q))
	rows, err := s.db.Query(`SELECT slug, name, author, license, source_url, ref, sha256, swatches, toml_cache, installs, rating, broken, updated_at, created_at FROM themes ORDER BY slug`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Theme
	for rows.Next() {
		t, err := scanTheme(rows)
		if err != nil {
			return nil, err
		}
		if q != "" {
			hay := strings.ToLower(t.Slug + " " + t.Name + " " + t.Author)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, t)
	}
	if out == nil {
		out = []Theme{}
	}
	return out, rows.Err()
}

func (s *Store) Upsert(t Theme) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var existingAuthor string
	scanErr := s.db.QueryRow(`SELECT author FROM themes WHERE slug = ?`, t.Slug).
		Scan(&existingAuthor)
	if scanErr != nil && !errors.Is(scanErr, sql.ErrNoRows) {
		return scanErr
	}
	now := t.UpdatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	sw, err := json.Marshal(t.Swatches)
	if err != nil {
		return err
	}
	if errors.Is(scanErr, sql.ErrNoRows) {
		if t.CreatedAt.IsZero() {
			t.CreatedAt = now
		}
		_, err = s.db.Exec(`INSERT INTO themes (slug, name, author, license, source_url, ref, sha256, swatches, toml_cache, installs, rating, broken, updated_at, created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			t.Slug, t.Name, t.Author, t.License, t.SourceURL, t.Ref, t.SHA256, string(sw), t.TOMLCache, t.Installs, t.Rating, boolInt(t.Broken), now.UTC().Format(time.RFC3339), t.CreatedAt.UTC().Format(time.RFC3339))
		return err
	}
	if existingAuthor != t.Author {
		return ErrSlugTaken
	}
	_, err = s.db.Exec(`UPDATE themes SET name=?, license=?, source_url=?, ref=?, sha256=?, swatches=?, toml_cache=?, broken=?, updated_at=? WHERE slug=?`,
		t.Name, t.License, t.SourceURL, t.Ref, t.SHA256, string(sw), t.TOMLCache, boolInt(t.Broken), now.UTC().Format(time.RFC3339), t.Slug)
	return err
}

func (s *Store) MarkBroken(slug string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if at.IsZero() {
		at = time.Now().UTC()
	}
	res, err := s.db.Exec(`UPDATE themes SET broken=1, updated_at=? WHERE slug=?`, at.UTC().Format(time.RFC3339), slug)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) PutVote(slug, login string, value int) (rating float64, count int, err error) {
	if value < 1 || value > 5 {
		return 0, 0, ErrBadVote
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var exists string
	if err := s.db.QueryRow(`SELECT slug FROM themes WHERE slug=?`, slug).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, 0, ErrNotFound
		}
		return 0, 0, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = s.db.Exec(`INSERT INTO votes (slug, login, value, updated_at) VALUES (?,?,?,?)
ON CONFLICT(slug, login) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`,
		slug, login, value, now)
	if err != nil {
		return 0, 0, err
	}
	if err := s.db.QueryRow(`SELECT COALESCE(AVG(value),0), COUNT(*) FROM votes WHERE slug=?`, slug).Scan(&rating, &count); err != nil {
		return 0, 0, err
	}
	rating = float64(int(rating*10+0.5)) / 10
	_, err = s.db.Exec(`UPDATE themes SET rating=? WHERE slug=?`, rating, slug)
	return rating, count, err
}

func (s *Store) VoteOf(slug, login string) (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var v int
	err := s.db.QueryRow(`SELECT value FROM votes WHERE slug=? AND login=?`, slug, login).Scan(&v)
	if err != nil {
		return 0, false
	}
	return v, true
}

func (s *Store) VoteCount(slug string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM votes WHERE slug=?`, slug).Scan(&n)
	return n
}

func (s *Store) DeleteSession(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.db.Exec(`DELETE FROM sessions WHERE token=?`, token)
}

func (s *Store) IncInstalls(slug string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.Exec(`UPDATE themes SET installs = installs + 1 WHERE slug=?`, slug)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return 0, ErrNotFound
	}
	var installs int
	if err := s.db.QueryRow(`SELECT installs FROM themes WHERE slug=?`, slug).Scan(&installs); err != nil {
		return 0, err
	}
	return installs, nil
}

func (s *Store) PutSession(token, login string, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	_, err := s.db.Exec(`INSERT INTO sessions (token, login, created_at, expires_at) VALUES (?,?,?,?)`,
		token, login, now.Format(time.RFC3339), now.Add(ttl).Format(time.RFC3339))
	return err
}

func (s *Store) SessionLogin(token string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var login, exp string
	err := s.db.QueryRow(`SELECT login, expires_at FROM sessions WHERE token=?`, token).Scan(&login, &exp)
	if err != nil {
		return "", false
	}
	t, err := time.Parse(time.RFC3339, exp)
	if err != nil || time.Now().UTC().After(t) {
		return "", false
	}
	return login, true
}

func (s *Store) PutOAuthState(state string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`INSERT INTO oauth_states (state, created_at) VALUES (?,?)`, state, time.Now().UTC().Format(time.RFC3339))
	return err
}

func (s *Store) TakeOAuthState(state string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	var created string
	err := s.db.QueryRow(`SELECT created_at FROM oauth_states WHERE state=?`, state).Scan(&created)
	if err != nil {
		return false
	}
	_, _ = s.db.Exec(`DELETE FROM oauth_states WHERE state=?`, state)
	t, err := time.Parse(time.RFC3339, created)
	if err != nil || time.Now().UTC().Sub(t) > 10*time.Minute {
		return false
	}
	return true
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTheme(row rowScanner) (Theme, error) {
	var t Theme
	var sw string
	var broken int
	var updated, created string
	var cache []byte
	err := row.Scan(&t.Slug, &t.Name, &t.Author, &t.License, &t.SourceURL, &t.Ref, &t.SHA256, &sw, &cache, &t.Installs, &t.Rating, &broken, &updated, &created)
	if err != nil {
		return Theme{}, err
	}
	t.TOMLCache = cache
	t.Broken = broken != 0
	if sw != "" {
		_ = json.Unmarshal([]byte(sw), &t.Swatches)
	}
	if t.Swatches == nil {
		t.Swatches = map[string]string{}
	}
	t.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	t.CreatedAt, _ = time.Parse(time.RFC3339, created)
	return t, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *Store) Ping() error {
	if s == nil || s.db == nil {
		return fmt.Errorf("store closed")
	}
	return s.db.Ping()
}
