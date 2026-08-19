package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/noomz/stm-portal/internal/sourceurl"
)

const MaxBytes = 65536
const maxHops = 4

var (
	ErrNotFound = errors.New("palette not found")
	ErrTooLarge = errors.New("palette exceeds 64 KiB")
)

// Fetcher returns palette bytes. Tests inject a stub; production uses Client.
type Fetcher interface {
	Fetch(ctx context.Context, fetchURL string) (body []byte, landed string, err error)
}

// Map is an in-memory fetcher. Tests must not use the live network.
type Map map[string][]byte

func (m Map) Fetch(_ context.Context, fetchURL string) ([]byte, string, error) {
	b, ok := m[fetchURL]
	if !ok {
		return nil, "", ErrNotFound
	}
	if len(b) > MaxBytes {
		return nil, "", ErrTooLarge
	}
	out := make([]byte, len(b))
	copy(out, b)
	return out, fetchURL, nil
}

// Client is a real HTTPS GET with redirect hops re-checked against the allowlist.
type Client struct {
	HTTP *http.Client
}

func NewClient() *Client {
	c := &Client{}
	c.HTTP = &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxHops {
				return fmt.Errorf("too many redirects")
			}
			return validateRequestURL(req.URL.String())
		},
	}
	return c
}

func (c *Client) Fetch(ctx context.Context, fetchURL string) ([]byte, string, error) {
	if err := validateRequestURL(fetchURL); err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fetchURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "stm-portal/0.1 (+https://github.com/noomz/stm-portal)")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, "", ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("fetch status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(body) > MaxBytes {
		return nil, "", ErrTooLarge
	}
	landed := fetchURL
	if resp.Request != nil && resp.Request.URL != nil {
		landed = resp.Request.URL.String()
	}
	return body, landed, nil
}

func validateRequestURL(raw string) error {
	_, err := sourceurl.Parse(raw)
	return err
}
