package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

// TestDefaultEndpointsAreIcons8 guards the production base URLs: they must point
// at the real icons8.com hosts. A bulk edit once silently rewrote these, and
// httptest-injected URLs in the other tests would not have caught it.
func TestDefaultEndpointsAreIcons8(t *testing.T) {
	for name, u := range map[string]string{
		"defaultBaseURL":          defaultBaseURL,
		"defaultPlatformsBaseURL": defaultPlatformsBaseURL,
		"downloadBaseURL":         downloadBaseURL,
	} {
		if !strings.Contains(u, "icons8.com") {
			t.Errorf("%s = %q, want an icons8.com host", name, u)
		}
	}
}

func TestIconsPageURL(t *testing.T) {
	got := iconsPageURL("https://api.example/latest", 200, "ios")
	for _, want := range []string{"amount=100", "offset=200", "ai=true", "language=en-US", "sortBy=mostDownloaded", "style=ios"} {
		if !strings.Contains(got, want) {
			t.Errorf("URL %q missing %q", got, want)
		}
	}
	// An empty style omits the parameter entirely.
	if strings.Contains(iconsPageURL("https://api.example/latest", 0, ""), "style=") {
		t.Error("empty style should not add a style parameter")
	}
}

func TestPlatformsPageURLLiteralCommas(t *testing.T) {
	got := platformsPageURL("https://api.example/platforms", 2)
	if !strings.Contains(got, "select=apiCode,title,totalIcons") {
		t.Errorf("select fields should use literal commas: %q", got)
	}
	if strings.Contains(got, "%2C") {
		t.Errorf("commas must not be percent-encoded: %q", got)
	}
	for _, want := range []string{"limit=50", "sort=lastIconsUploaded", "page=2"} {
		if !strings.Contains(got, want) {
			t.Errorf("URL %q missing %q", got, want)
		}
	}
}

// iconPager serves a paginated icon list: `pages` full pages of pageSize icons
// followed by a final short page of `tail` icons. It counts requests.
func iconPager(t *testing.T, full, tail int, hits *int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(hits, 1)
		off, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		page := off / pageSize
		n := tail
		if page < full {
			n = pageSize
		}
		icons := make([]Icon, n)
		for i := range n {
			id := fmt.Sprintf("id-%d-%d", page, i)
			icons[i] = Icon{ID: id, Name: id}
		}
		_ = json.NewEncoder(w).Encode(IconResponse{Success: true, Icons: icons})
	}))
}

func TestFetchAllIconsShortPage(t *testing.T) {
	var hits int32
	srv := iconPager(t, 0, 3, &hits) // one short page of 3
	defer srv.Close()

	icons, err := fetchAllIcons(context.Background(), srv.Client(), srv.URL, "ios", true, quietLogger(), nil)
	if err != nil {
		t.Fatalf("fetchAllIcons: %v", err)
	}
	if len(icons) != 3 {
		t.Errorf("got %d icons, want 3", len(icons))
	}
	if hits != 1 {
		t.Errorf("requests = %d, want 1 (short page stops pagination)", hits)
	}
}

func TestFetchAllIconsPaginates(t *testing.T) {
	var hits int32
	srv := iconPager(t, 1, 20, &hits) // one full page (100) + a short page (20)
	defer srv.Close()

	icons, err := fetchAllIcons(context.Background(), srv.Client(), srv.URL, "", true, quietLogger(), nil)
	if err != nil {
		t.Fatalf("fetchAllIcons: %v", err)
	}
	if len(icons) != pageSize+20 {
		t.Errorf("got %d icons, want %d", len(icons), pageSize+20)
	}
	if hits != 2 {
		t.Errorf("requests = %d, want 2", hits)
	}
	// Order is preserved: first page precedes second.
	if icons[0].ID != "id-0-0" || icons[pageSize].ID != "id-1-0" {
		t.Errorf("icon order not preserved: %q ... %q", icons[0].ID, icons[pageSize].ID)
	}
}

func TestFetchAllIconsEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(IconResponse{Success: true, Icons: nil})
	}))
	defer srv.Close()

	icons, err := fetchAllIcons(context.Background(), srv.Client(), srv.URL, "ios", true, quietLogger(), nil)
	if err != nil {
		t.Fatalf("fetchAllIcons: %v", err)
	}
	if len(icons) != 0 {
		t.Errorf("got %d icons, want 0", len(icons))
	}
}

func TestFetchAllIconsSuccessFalseStops(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(IconResponse{Success: false, Icons: []Icon{{ID: "x", Name: "x"}}})
	}))
	defer srv.Close()

	icons, err := fetchAllIcons(context.Background(), srv.Client(), srv.URL, "ios", true, quietLogger(), nil)
	if err != nil {
		t.Fatalf("fetchAllIcons: %v", err)
	}
	if len(icons) != 0 {
		t.Errorf("got %d icons, want 0 (success:false halts before appending)", len(icons))
	}
}

func TestFetchAllIconsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	if _, err := fetchAllIcons(context.Background(), srv.Client(), srv.URL, "ios", true, quietLogger(), nil); err == nil {
		t.Error("expected an error for HTTP 500, got nil")
	}
}

func TestFetchAllPlatformsDedupAndOrder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		var docs []Platform
		switch page {
		case 1:
			docs = []Platform{{APICode: "a", Title: "A"}, {APICode: "b", Title: "B"}}
		case 2:
			docs = []Platform{{APICode: "b", Title: "B"}, {APICode: "c", Title: "C"}} // b duplicate
		default:
			docs = []Platform{{APICode: "d", Title: "D"}}
		}
		_ = json.NewEncoder(w).Encode(PlatformResponse{Success: true, Pages: 3, Docs: docs})
	}))
	defer srv.Close()

	got, err := fetchAllPlatforms(context.Background(), srv.Client(), srv.URL, true, quietLogger(), nil)
	if err != nil {
		t.Fatalf("fetchAllPlatforms: %v", err)
	}
	var codes []string
	for _, p := range got {
		codes = append(codes, p.APICode)
	}
	if strings.Join(codes, ",") != "a,b,c,d" {
		t.Errorf("codes = %v, want [a b c d] (deduped, first-seen order)", codes)
	}
}

func TestFetchAllPlatformsNoNewStops(t *testing.T) {
	// The server always returns the same page with Pages=0, so termination must
	// come from the "no new platforms" guard rather than the page count.
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&hits, 1)
		_ = json.NewEncoder(w).Encode(PlatformResponse{
			Success: true, Pages: 0,
			Docs: []Platform{{APICode: "a", Title: "A"}},
		})
	}))
	defer srv.Close()

	got, err := fetchAllPlatforms(context.Background(), srv.Client(), srv.URL, true, quietLogger(), nil)
	if err != nil {
		t.Fatalf("fetchAllPlatforms: %v", err)
	}
	if len(got) != 1 {
		t.Errorf("got %d platforms, want 1", len(got))
	}
	if hits > 2 {
		t.Errorf("requests = %d, want <= 2 (no-new-platforms guard must terminate)", hits)
	}
}

func TestFetchPageCachingRoundTrip(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	fullURL := srv.URL + "/cache-roundtrip"
	t.Cleanup(func() { _ = os.Remove(cachePath(fullURL)) })

	// First call populates the cache; second must be served from disk.
	for range 2 {
		if _, err := fetchPage(context.Background(), srv.Client(), fullURL, false, quietLogger()); err != nil {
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
	// With noCache, nothing is read or written; both calls hit the server.
	for range 2 {
		if _, err := fetchPage(context.Background(), srv.Client(), fullURL, true, quietLogger()); err != nil {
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
	// A URL that was never cached is a miss.
	if _, ok := cacheRead("https://example.invalid/never-cached-" + t.Name()); ok {
		t.Error("cacheRead of an uncached URL = hit, want miss")
	}

	// A corrupt (non-JSON) entry is reported as a miss so the caller re-fetches.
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
