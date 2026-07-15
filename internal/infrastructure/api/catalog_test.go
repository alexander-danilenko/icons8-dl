package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/alexander-danilenko/icons8-dl/internal/domain"
)

// TestDefaultEndpointsAreIcons8 guards the production base URLs: they must point
// at the real icons8.com hosts. A bulk edit once silently rewrote these, and
// httptest-injected URLs in the other tests would not have caught it.
func TestDefaultEndpointsAreIcons8(t *testing.T) {
	for name, u := range map[string]string{
		"DefaultIconsBaseURL":      DefaultIconsBaseURL,
		"DefaultStylePacksBaseURL": DefaultStylePacksBaseURL,
		"DefaultDownloadBaseURL":   DefaultDownloadBaseURL,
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
	if strings.Contains(iconsPageURL("https://api.example/latest", 0, ""), "style=") {
		t.Error("empty style should not add a style parameter")
	}
}

func TestStylePacksPageURLLiteralCommas(t *testing.T) {
	got := stylePacksPageURL("https://api.example/platforms", 2)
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

func TestIconsShortPage(t *testing.T) {
	var hits int32
	srv := iconPager(t, 0, 3, &hits) // one short page of 3
	defer srv.Close()

	icons, err := testCatalog(srv).Icons(context.Background(), "ios", nil)
	if err != nil {
		t.Fatalf("Icons: %v", err)
	}
	if len(icons) != 3 {
		t.Errorf("got %d icons, want 3", len(icons))
	}
	if hits != 1 {
		t.Errorf("requests = %d, want 1 (short page stops pagination)", hits)
	}
}

func TestIconsPaginates(t *testing.T) {
	var hits int32
	srv := iconPager(t, 1, 20, &hits) // one full page (100) + a short page (20)
	defer srv.Close()

	icons, err := testCatalog(srv).Icons(context.Background(), "", nil)
	if err != nil {
		t.Fatalf("Icons: %v", err)
	}
	if len(icons) != domain.PageSize+20 {
		t.Errorf("got %d icons, want %d", len(icons), domain.PageSize+20)
	}
	if hits != 2 {
		t.Errorf("requests = %d, want 2", hits)
	}
	if icons[0].ID != "id-0-0" || icons[domain.PageSize].ID != "id-1-0" {
		t.Errorf("icon order not preserved: %q ... %q", icons[0].ID, icons[domain.PageSize].ID)
	}
}

func TestIconsEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(domain.IconResponse{Success: true, Icons: nil})
	}))
	defer srv.Close()

	icons, err := testCatalog(srv).Icons(context.Background(), "ios", nil)
	if err != nil {
		t.Fatalf("Icons: %v", err)
	}
	if len(icons) != 0 {
		t.Errorf("got %d icons, want 0", len(icons))
	}
}

func TestIconsSuccessFalseStops(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(domain.IconResponse{Success: false, Icons: []domain.Icon{{ID: "x", Name: "x"}}})
	}))
	defer srv.Close()

	icons, err := testCatalog(srv).Icons(context.Background(), "ios", nil)
	if err != nil {
		t.Fatalf("Icons: %v", err)
	}
	if len(icons) != 0 {
		t.Errorf("got %d icons, want 0 (success:false halts before appending)", len(icons))
	}
}

func TestIconsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	if _, err := testCatalog(srv).Icons(context.Background(), "ios", nil); err == nil {
		t.Error("expected an error for HTTP 500, got nil")
	}
}

func TestIconsOnPageReportsRunningCount(t *testing.T) {
	var hits int32
	srv := iconPager(t, 1, 20, &hits) // 100 + 20 across two pages
	defer srv.Close()

	var counts []int
	_, err := testCatalog(srv).Icons(context.Background(), "ios", func(count int) {
		counts = append(counts, count)
	})
	if err != nil {
		t.Fatalf("Icons: %v", err)
	}
	if len(counts) != 2 || counts[0] != domain.PageSize || counts[1] != domain.PageSize+20 {
		t.Errorf("onPage counts = %v, want [100 120] (running totals)", counts)
	}
}

func TestIconStylePacksDedupAndOrder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		var docs []domain.IconStylePack
		switch page {
		case 1:
			docs = []domain.IconStylePack{{APICode: "a", Title: "A"}, {APICode: "b", Title: "B"}}
		case 2:
			docs = []domain.IconStylePack{{APICode: "b", Title: "B"}, {APICode: "c", Title: "C"}} // b duplicate
		default:
			docs = []domain.IconStylePack{{APICode: "d", Title: "D"}}
		}
		_ = json.NewEncoder(w).Encode(domain.IconStylePackResponse{Success: true, Pages: 3, Docs: docs})
	}))
	defer srv.Close()

	got, err := testCatalog(srv).IconStylePacks(context.Background(), nil)
	if err != nil {
		t.Fatalf("IconStylePacks: %v", err)
	}
	var codes []string
	for _, p := range got {
		codes = append(codes, p.APICode)
	}
	if strings.Join(codes, ",") != "a,b,c,d" {
		t.Errorf("codes = %v, want [a b c d] (deduped, first-seen order)", codes)
	}
}

func TestIconStylePacksNoNewStops(t *testing.T) {
	// The server always returns the same page with Pages=0, so termination must
	// come from the "no new packs" guard rather than the page count.
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&hits, 1)
		_ = json.NewEncoder(w).Encode(domain.IconStylePackResponse{
			Success: true, Pages: 0,
			Docs: []domain.IconStylePack{{APICode: "a", Title: "A"}},
		})
	}))
	defer srv.Close()

	got, err := testCatalog(srv).IconStylePacks(context.Background(), nil)
	if err != nil {
		t.Fatalf("IconStylePacks: %v", err)
	}
	if len(got) != 1 {
		t.Errorf("got %d packs, want 1", len(got))
	}
	if hits > 2 {
		t.Errorf("requests = %d, want <= 2 (no-new guard must terminate)", hits)
	}
}
