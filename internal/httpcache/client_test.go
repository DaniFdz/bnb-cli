package httpcache

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newTestClient(t *testing.T, noCache bool) *Client {
	t.Helper()
	c := New(noCache)
	c.dir = t.TempDir()
	c.spacing = 0
	return c
}

func counterServer(t *testing.T, status int, body string) (*httptest.Server, *atomic.Int64, *atomic.Value) {
	t.Helper()
	var hits atomic.Int64
	var seen atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		seen.Store(r.Header)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, &hits, &seen
}

func TestGetCachesResponse(t *testing.T) {
	srv, hits, seen := counterServer(t, http.StatusOK, "<html>hello</html>")
	c := newTestClient(t, false)
	ctx := context.Background()

	first, err := c.Get(ctx, srv.URL+"/rooms/1", nil, time.Minute)
	if err != nil {
		t.Fatalf("first get: %v", err)
	}
	second, err := c.Get(ctx, srv.URL+"/rooms/1", nil, time.Minute)
	if err != nil {
		t.Fatalf("second get: %v", err)
	}
	if string(first) != "<html>hello</html>" || string(second) != string(first) {
		t.Fatalf("unexpected bodies: %q %q", first, second)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("expected 1 request, got %d", got)
	}

	h := seen.Load().(http.Header)
	if got := h.Get("User-Agent"); got != userAgent {
		t.Fatalf("unexpected user agent %q", got)
	}
	if got := h.Get("Accept-Language"); got != acceptLanguage {
		t.Fatalf("unexpected accept-language %q", got)
	}
}

func TestGetCacheKeyVariesByHeadersAndNormalizedURL(t *testing.T) {
	srv, hits, _ := counterServer(t, http.StatusOK, "body")
	c := newTestClient(t, false)
	ctx := context.Background()

	if _, err := c.Get(ctx, srv.URL+"/a?b=2&a=1", nil, time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(ctx, srv.URL+"/a?a=1&b=2#frag", nil, time.Minute); err != nil {
		t.Fatal(err)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("normalized url should hit cache, got %d requests", got)
	}
	if _, err := c.Get(ctx, srv.URL+"/a?a=1&b=2", map[string]string{"X-Test": "1"}, time.Minute); err != nil {
		t.Fatal(err)
	}
	if got := hits.Load(); got != 2 {
		t.Fatalf("headers must change the cache key, got %d requests", got)
	}
}

func TestGetRespectsTTLAndNoCache(t *testing.T) {
	srv, hits, _ := counterServer(t, http.StatusOK, "body")
	ctx := context.Background()

	c := newTestClient(t, false)
	if _, err := c.Get(ctx, srv.URL, nil, time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(ctx, srv.URL, nil, time.Nanosecond); err != nil {
		t.Fatal(err)
	}
	if got := hits.Load(); got != 2 {
		t.Fatalf("expired entry should refetch, got %d requests", got)
	}

	noCache := newTestClient(t, true)
	for i := 0; i < 2; i++ {
		if _, err := noCache.Get(ctx, srv.URL, nil, time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	if got := hits.Load(); got != 4 {
		t.Fatalf("noCache should always fetch, got %d requests", got)
	}
	if entries, err := os.ReadDir(noCache.dir); err == nil && len(entries) != 0 {
		t.Fatalf("noCache wrote %d cache files", len(entries))
	}
}

func TestCacheWritesAtomically(t *testing.T) {
	srv, _, _ := counterServer(t, http.StatusOK, "payload")
	c := newTestClient(t, false)
	if _, err := c.Get(context.Background(), srv.URL+"/x", nil, time.Minute); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected exactly one cache file, got %d", len(entries))
	}
	name := entries[0].Name()
	if filepath.Ext(name) != ".json" {
		t.Fatalf("expected .json cache file, got %q", name)
	}
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".tmp" {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
}

func TestGetReturnsStatusErrorWithoutRetry(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusGone, http.StatusTooManyRequests} {
		srv, hits, _ := counterServer(t, status, "<html>blocked</html>")
		c := newTestClient(t, false)
		_, err := c.Get(context.Background(), srv.URL+"/rooms/1", nil, time.Minute)
		if err == nil {
			t.Fatalf("status %d: expected error", status)
		}
		var statusErr *HTTPStatusError
		if !errors.As(err, &statusErr) {
			t.Fatalf("status %d: got %T, want *HTTPStatusError", status, err)
		}
		if statusErr.StatusCode != status {
			t.Fatalf("status %d: got %d", status, statusErr.StatusCode)
		}
		if statusErr.BodySnippet != "<html>blocked</html>" {
			t.Fatalf("unexpected snippet %q", statusErr.BodySnippet)
		}
		if got := hits.Load(); got != 1 {
			t.Fatalf("status %d: must not retry, got %d requests", status, got)
		}
		if entries, err := os.ReadDir(c.dir); err == nil && len(entries) != 0 {
			t.Fatalf("status %d: error response was cached", status)
		}
	}
}

func TestGetSpacesRequestsPerHost(t *testing.T) {
	srv, _, _ := counterServer(t, http.StatusOK, "body")
	c := New(true)
	c.dir = t.TempDir()
	c.spacing = 120 * time.Millisecond

	start := time.Now()
	for i := 0; i < 3; i++ {
		if _, err := c.Get(context.Background(), srv.URL+"/p", nil, 0); err != nil {
			t.Fatal(err)
		}
	}
	if elapsed := time.Since(start); elapsed < 240*time.Millisecond {
		t.Fatalf("spacing not applied, three requests took %v", elapsed)
	}
}

func TestGetCachesNothingWithoutTTL(t *testing.T) {
	srv, hits, _ := counterServer(t, http.StatusOK, "body")
	c := newTestClient(t, false)
	for i := 0; i < 2; i++ {
		if _, err := c.Get(context.Background(), srv.URL, nil, 0); err != nil {
			t.Fatal(err)
		}
	}
	if got := hits.Load(); got != 2 {
		t.Fatalf("ttl 0 should bypass the cache, got %d requests", got)
	}
}

func TestGetRejectsOversizedBodyWithoutCaching(t *testing.T) {
	srv, _, _ := counterServer(t, http.StatusOK, strings.Repeat("x", maxBodyBytes+1))
	c := newTestClient(t, false)
	_, err := c.Get(context.Background(), srv.URL+"/huge", nil, time.Minute)
	if err == nil {
		t.Fatal("expected an error for an oversized body")
	}
	var statusErr *HTTPStatusError
	if errors.As(err, &statusErr) {
		t.Fatalf("oversize is not a status error: %v", err)
	}
	if entries, readErr := os.ReadDir(c.dir); readErr == nil && len(entries) != 0 {
		t.Fatalf("truncated page was cached: %d entries", len(entries))
	}
}

func TestRedirectsAreSpacedAndFollowed(t *testing.T) {
	var hits atomic.Int64
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("target"))
	}))
	defer targetSrv.Close()

	redirectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, targetSrv.URL+"/final", http.StatusMovedPermanently)
	}))
	defer redirectSrv.Close()

	c := New(true)
	c.dir = t.TempDir()
	c.spacing = 150 * time.Millisecond

	if _, err := c.Get(context.Background(), targetSrv.URL+"/first", nil, 0); err != nil {
		t.Fatalf("direct get: %v", err)
	}
	start := time.Now()
	body, err := c.Get(context.Background(), redirectSrv.URL+"/s/homes?query=x", nil, 0)
	if err != nil {
		t.Fatalf("get through redirect: %v", err)
	}
	if string(body) != "target" {
		t.Fatalf("body = %q", body)
	}
	if elapsed := time.Since(start); elapsed < 150*time.Millisecond {
		t.Fatalf("redirect hop was not spaced: %v", elapsed)
	}
	if hits.Load() != 2 {
		t.Fatalf("target hits = %d, want 2", hits.Load())
	}
}

func TestStatusErrorWinsOverBodyProblems(t *testing.T) {
	srv, _, _ := counterServer(t, http.StatusForbidden, strings.Repeat("y", maxBodyBytes+1))
	c := newTestClient(t, false)
	_, err := c.Get(context.Background(), srv.URL, nil, time.Minute)
	var statusErr *HTTPStatusError
	if !errors.As(err, &statusErr) || statusErr.StatusCode != http.StatusForbidden {
		t.Fatalf("got %v, want a 403 HTTPStatusError even with an oversized body", err)
	}
}

func TestMalformedQueryKeepsDistinctCacheKeys(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(r.URL.RawQuery))
	}))
	defer srv.Close()

	c := newTestClient(t, false)
	first, err := c.Get(context.Background(), srv.URL+"/x?a=%zz", nil, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	second, err := c.Get(context.Background(), srv.URL+"/x", nil, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 2 {
		t.Fatalf("malformed query shared a cache key with a clean one: %d requests", hits.Load())
	}
	if string(first) == string(second) {
		t.Fatalf("both responses were %q", first)
	}
}

func TestSlowFetchDoesNotBlockOtherHosts(t *testing.T) {
	var calls atomic.Int64
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		time.Sleep(400 * time.Millisecond)
		_, _ = w.Write([]byte("slow"))
	}))
	defer slowSrv.Close()
	otherSrv, otherHits, _ := counterServer(t, http.StatusOK, "fast")

	c := New(true)
	c.dir = t.TempDir()
	c.spacing = 0
	slowDone := make(chan struct{})
	go func() {
		defer close(slowDone)
		_, _ = c.Get(context.Background(), slowSrv.URL+"/slow", nil, 0)
	}()
	time.Sleep(50 * time.Millisecond)

	start := time.Now()
	body, err := c.Get(context.Background(), otherSrv.URL+"/fast", nil, 0)
	if err != nil {
		t.Fatalf("get from the other host: %v", err)
	}
	if string(body) != "fast" || otherHits.Load() != 1 {
		t.Fatalf("body = %q hits = %d", body, otherHits.Load())
	}
	if elapsed := time.Since(start); elapsed > 300*time.Millisecond {
		t.Fatalf("the other host waited %v behind a slow fetch", elapsed)
	}
	<-slowDone
	if calls.Load() != 1 {
		t.Fatalf("slow calls = %d", calls.Load())
	}
}

func TestHeaderCaseDoesNotChangeCacheKey(t *testing.T) {
	srv, hits, _ := counterServer(t, http.StatusOK, "body")
	c := newTestClient(t, false)
	ctx := context.Background()
	if _, err := c.Get(ctx, srv.URL, map[string]string{"x-a": "1", "X-B": "2"}, time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(ctx, srv.URL, map[string]string{"X-A": "1", "x-b": "2"}, time.Minute); err != nil {
		t.Fatal(err)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("header case produced %d requests, want 1 cache hit", got)
	}
}

func TestSpacingIgnoresHostCase(t *testing.T) {
	srv, _, _ := counterServer(t, http.StatusOK, "body")
	port := strings.TrimPrefix(srv.URL, "http://127.0.0.1:")

	c := New(true)
	c.dir = t.TempDir()
	c.spacing = 150 * time.Millisecond

	start := time.Now()
	if _, err := c.Get(context.Background(), "http://localhost:"+port+"/a", nil, 0); err != nil {
		t.Skipf("localhost not resolvable here: %v", err)
	}
	if _, err := c.Get(context.Background(), "http://LOCALHOST:"+port+"/b", nil, 0); err != nil {
		t.Skipf("uppercase host not resolvable here: %v", err)
	}
	if elapsed := time.Since(start); elapsed < 150*time.Millisecond {
		t.Fatalf("host case bypassed the per-host spacing: %v", elapsed)
	}
}

func TestDuplicateCaseHeadersPickOneDeterministicValue(t *testing.T) {
	for i := 0; i < 10; i++ {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(r.Header.Get("X-Locale")))
		}))
		c := New(true)
		c.dir = t.TempDir()
		body, err := c.Get(context.Background(), srv.URL, map[string]string{"X-Locale": "en", "x-locale": "fr"}, 0)
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != "en" {
			t.Fatalf("sent %q, want the deterministic lowercase-sorted pick \"en\"", body)
		}
	}
}

func TestDuplicateCaseHeadersShareOneCacheEntry(t *testing.T) {
	srv, hits, _ := counterServer(t, http.StatusOK, "body")
	c := newTestClient(t, false)
	if _, err := c.Get(context.Background(), srv.URL, map[string]string{"X-Locale": "en", "x-locale": "fr"}, time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(context.Background(), srv.URL, map[string]string{"x-LOCALE": "en"}, time.Minute); err != nil {
		t.Fatal(err)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("requests = %d, want 1: the effective header set must match the cached one", got)
	}
}
