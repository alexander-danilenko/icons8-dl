package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
)

func TestFetchPageCachingRoundTrip(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	fullURL := srv.URL + "/cache-roundtrip"
	t.Cleanup(func() { _ = os.Remove(cachePath(fullURL)) })

	cat := &Catalog{HTTP: srv.Client(), NoCache: false, Log: quietLogger()}
	// First call populates the cache; second must be served from disk.
	for range 2 {
		if _, err := cat.fetchPage(context.Background(), fullURL); err != nil {
			t.Fatalf("fetchPage: %v", err)
		}
	}
	if hits != 1 {
		t.Errorf("server hits = %d, want 1 (second call should hit the cache)", hits)
	}
}

func TestFetchPageNoCacheBypasses(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	fullURL := srv.URL + "/no-cache"
	cat := &Catalog{HTTP: srv.Client(), NoCache: true, Log: quietLogger()}
	for range 2 {
		if _, err := cat.fetchPage(context.Background(), fullURL); err != nil {
			t.Fatalf("fetchPage: %v", err)
		}
	}
	if hits != 2 {
		t.Errorf("server hits = %d, want 2 (--no-cache bypasses the cache)", hits)
	}
	if _, err := os.Stat(cachePath(fullURL)); !os.IsNotExist(err) {
		t.Errorf("no cache file should be written with noCache, err=%v", err)
		_ = os.Remove(cachePath(fullURL))
	}
}

func TestCacheReadMissAndCorrupt(t *testing.T) {
	if _, ok := cacheRead("https://example.invalid/never-cached-" + t.Name()); ok {
		t.Error("cacheRead of an uncached URL = hit, want miss")
	}

	badURL := "https://example.invalid/corrupt-" + t.Name()
	if err := os.MkdirAll(cacheDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cachePath(badURL), []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(cachePath(badURL)) })
	if _, ok := cacheRead(badURL); ok {
		t.Error("cacheRead of a corrupt entry = hit, want miss")
	}
}

func TestCacheWriteThenRead(t *testing.T) {
	url := "https://example.invalid/roundtrip-" + t.Name()
	t.Cleanup(func() { _ = os.Remove(cachePath(url)) })

	if err := cacheWrite(url, []byte(`{"a":1}`)); err != nil {
		t.Fatalf("cacheWrite: %v", err)
	}
	got, ok := cacheRead(url)
	if !ok {
		t.Fatal("cacheRead after cacheWrite = miss, want hit")
	}
	if !json.Valid(got) {
		t.Errorf("cached bytes are not valid JSON: %q", got)
	}
}
