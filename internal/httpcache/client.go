package httpcache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	userAgent      = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	acceptLanguage = "en-US,en;q=0.9"
	maxBodyBytes   = 8 << 20
	snippetRunes   = 160
	requestTimeout = 30 * time.Second
)

var defaultSpacing = 2 * time.Second

type HTTPStatusError struct {
	StatusCode  int
	URL         string
	BodySnippet string
}

func (e *HTTPStatusError) Error() string {
	status := strings.TrimSpace(fmt.Sprintf("%d %s", e.StatusCode, http.StatusText(e.StatusCode)))
	msg := fmt.Sprintf("http %s for %s", status, e.URL)
	if e.BodySnippet != "" {
		msg += ": " + e.BodySnippet
	}
	return msg
}

type Client struct {
	noCache bool
	dir     string
	spacing time.Duration
	http    *http.Client
	mu      sync.Mutex
	next    map[string]time.Time
}

func New(noCache bool) *Client {
	c := &Client{
		noCache: noCache,
		spacing: defaultSpacing,
		next:    map[string]time.Time{},
	}
	c.http = &http.Client{
		Timeout: requestTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			return c.reserve(req.Context(), req.URL.Host)
		},
	}
	if dir, err := os.UserCacheDir(); err == nil {
		c.dir = filepath.Join(dir, "bnb")
	}
	return c
}

func (c *Client) Get(ctx context.Context, rawURL string, headers map[string]string, ttl time.Duration) ([]byte, error) {
	effective := normalizeHeaders(headers)
	key := cacheKey(rawURL, effective)
	if c.usableCache() && ttl > 0 {
		if body, ok := c.readCache(key, ttl); ok {
			return body, nil
		}
	}
	body, err := c.fetch(ctx, rawURL, effective)
	if err != nil {
		return nil, err
	}
	if c.usableCache() && ttl > 0 {
		c.writeCache(key, rawURL, body)
	}
	return body, nil
}

func (c *Client) Invalidate(rawURL string, headers map[string]string) {
	if !c.usableCache() {
		return
	}
	os.Remove(c.path(cacheKey(rawURL, normalizeHeaders(headers))))
}

func (c *Client) usableCache() bool {
	return !c.noCache && c.dir != ""
}

func (c *Client) fetch(ctx context.Context, rawURL string, headers []header) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid url %q: %w", rawURL, err)
	}
	if err := c.reserve(ctx, u.Host); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept-Language", acceptLanguage)
	for _, entry := range headers {
		req.Header.Set(entry.name, entry.value)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, &HTTPStatusError{
			StatusCode:  resp.StatusCode,
			URL:         rawURL,
			BodySnippet: snippet(body),
		}
	}
	if readErr != nil {
		return nil, readErr
	}
	if len(body) > maxBodyBytes {
		return nil, fmt.Errorf("response from %s exceeds %d bytes, refusing to cache a truncated page", rawURL, maxBodyBytes)
	}
	return body, nil
}

func (c *Client) reserve(ctx context.Context, host string) error {
	if c.spacing <= 0 {
		return nil
	}
	host = strings.ToLower(host)
	c.mu.Lock()
	slot := time.Now()
	if next := c.next[host]; next.After(slot) {
		slot = next
	}
	c.next[host] = slot.Add(c.spacing)
	c.mu.Unlock()

	wait := time.Until(slot)
	if wait <= 0 {
		return nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

type header struct {
	name  string
	value string
}

func normalizeHeaders(headers map[string]string) []header {
	entries := make([]header, 0, len(headers))
	for name, value := range headers {
		entries = append(entries, header{name: strings.ToLower(name), value: value})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].name != entries[j].name {
			return entries[i].name < entries[j].name
		}
		return entries[i].value < entries[j].value
	})
	unique := entries[:0]
	for i, entry := range entries {
		if i > 0 && entries[i-1].name == entry.name {
			continue
		}
		unique = append(unique, entry)
	}
	return unique
}

func cacheKey(rawURL string, headers []header) string {
	h := sha256.New()
	h.Write([]byte(normalizeURL(rawURL)))
	for _, entry := range headers {
		h.Write([]byte{0})
		h.Write([]byte(entry.name))
		h.Write([]byte{0})
		h.Write([]byte(entry.value))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func normalizeURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return rawURL
	}
	u.Fragment = ""
	u.RawFragment = ""
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.RawQuery = query.Encode()
	return u.String()
}

func snippet(body []byte) string {
	s := strings.Join(strings.Fields(string(body)), " ")
	runes := []rune(s)
	if len(runes) > snippetRunes {
		return string(runes[:snippetRunes]) + "…"
	}
	return s
}

type cacheEntry struct {
	URL       string    `json:"url"`
	FetchedAt time.Time `json:"fetched_at"`
	Body      []byte    `json:"body"`
}

func (c *Client) path(key string) string {
	return filepath.Join(c.dir, key+".json")
}

func (c *Client) readCache(key string, ttl time.Duration) ([]byte, bool) {
	path := c.path(key)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var entry cacheEntry
	if err := json.Unmarshal(data, &entry); err != nil {
		return nil, false
	}
	if time.Since(entry.FetchedAt) > ttl {
		os.Remove(path)
		return nil, false
	}
	return entry.Body, true
}

func (c *Client) writeCache(key, rawURL string, body []byte) {
	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		return
	}
	data, err := json.Marshal(cacheEntry{URL: rawURL, FetchedAt: time.Now(), Body: body})
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(c.dir, key[:16]+"-*.tmp")
	if err != nil {
		return
	}
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(tmp.Name())
		return
	}
	if err := os.Rename(tmp.Name(), c.path(key)); err != nil {
		os.Remove(tmp.Name())
	}
}
