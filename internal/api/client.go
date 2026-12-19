// Package api is a rate-limited client for api.routeviews.org.
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const DefaultBase = "https://api.routeviews.org"

type Client struct {
	base    string
	key     string
	hc      *http.Client
	minGap  time.Duration // 1s guest, 100ms with key
	backoff time.Duration
	mu      sync.Mutex
	last    time.Time
}

func New(key, baseURL string) *Client {
	gap := time.Second
	if key != "" {
		gap = 100 * time.Millisecond
	}
	// Guests are 302-redirected to /guest/...; http.Client follows by default.
	return &Client{base: strings.TrimRight(baseURL, "/"), key: key, hc: &http.Client{Timeout: 120 * time.Second}, minGap: gap, backoff: 500 * time.Millisecond}
}

func (c *Client) wait(ctx context.Context) error {
	c.mu.Lock()
	d := time.Until(c.last.Add(c.minGap))
	if d < 0 {
		d = 0
	}
	c.last = time.Now().Add(d)
	c.mu.Unlock()
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Get fetches path (which may already carry a query string) plus q and decodes JSON into out.
func (c *Client) Get(ctx context.Context, path string, q url.Values, out any) error {
	u := c.base + path
	if len(q) > 0 {
		sep := "?"
		if strings.Contains(u, "?") {
			sep = "&"
		}
		u += sep + q.Encode()
	}
	var lastErr error
	for try := 0; try < 5; try++ {
		if try > 0 {
			select {
			case <-time.After(c.backoff << (try - 1)):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if err := c.wait(ctx); err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
		if err != nil {
			return err
		}
		if c.key != "" {
			req.Header.Set("Api-Key", c.key)
		}
		resp, err := c.hc.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		switch {
		case resp.StatusCode == 401 || resp.StatusCode == 403:
			return fmt.Errorf("invalid API key or access denied (HTTP %d)", resp.StatusCode)
		case resp.StatusCode == 429 || resp.StatusCode >= 500:
			lastErr = fmt.Errorf("HTTP %d from %s", resp.StatusCode, path)
			continue
		case resp.StatusCode != 200:
			return fmt.Errorf("HTTP %d from %s: %.200s", resp.StatusCode, path, body)
		}
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("decode %s: %w", path, err)
		}
		return nil
	}
	return fmt.Errorf("giving up on %s: %w", path, lastErr)
}

// Paginate walks {next,count,results} pages, calling each per result.
func (c *Client) Paginate(ctx context.Context, path string, q url.Values, each func(json.RawMessage) error) error {
	for {
		var page struct {
			Next    *string           `json:"next"`
			Results []json.RawMessage `json:"results"`
		}
		if err := c.Get(ctx, path, q, &page); err != nil {
			return err
		}
		for _, r := range page.Results {
			if err := each(r); err != nil {
				return err
			}
		}
		if page.Next == nil || *page.Next == "" {
			return nil
		}
		path, q = *page.Next, nil // next already carries its full query
	}
}
