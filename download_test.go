package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// quietLogger drops all records; download functions require a non-nil logger.
func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestSanitizeFilename(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"clean", "home", "home"},
		{"slash", "a/b", "a_b"},
		{"backslash", `a\b`, "a_b"},
		{"colon", "a:b", "a_b"},
		{"quote", `a"b`, "a_b"},
		{"angles", "a<b>c", "a_b_c"},
		{"pipe", "a|b", "a_b"},
		{"question", "a?b", "a_b"},
		{"star", "a*b", "a_b"},
		{"multiple", `a<b>:"/\|?*c`, "a_b________c"},
		{"unicode kept", "café", "café"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sanitizeFilename(tt.in); got != tt.want {
				t.Errorf("sanitizeFilename(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestResolveFilenamesUnique(t *testing.T) {
	dir := t.TempDir()
	icons := []Icon{{ID: "1", Name: "home"}, {ID: "2", Name: "settings"}}
	got := resolveFilenames(icons, dir)

	if got["1"] != filepath.Join(dir, "home.png") {
		t.Errorf("id 1 = %q, want home.png", got["1"])
	}
	if got["2"] != filepath.Join(dir, "settings.png") {
		t.Errorf("id 2 = %q, want settings.png", got["2"])
	}
}

func TestResolveFilenamesExistingFileConflict(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "home.png"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := resolveFilenames([]Icon{{ID: "1", Name: "home"}}, dir)
	if got["1"] != filepath.Join(dir, "home(1).png") {
		t.Errorf("id 1 = %q, want home(1).png", got["1"])
	}
}

func TestResolveFilenamesDuplicateBatch(t *testing.T) {
	dir := t.TempDir()
	icons := []Icon{
		{ID: "1", Name: "home"},
		{ID: "2", Name: "home"},
		{ID: "3", Name: "home"},
	}
	got := resolveFilenames(icons, dir)
	want := map[string]string{
		"1": filepath.Join(dir, "home.png"),
		"2": filepath.Join(dir, "home(1).png"),
		"3": filepath.Join(dir, "home(2).png"),
	}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("id %s = %q, want %q", id, got[id], w)
		}
	}
}

func TestResolveFilenamesCaseInsensitive(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Home.PNG"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := resolveFilenames([]Icon{{ID: "1", Name: "home"}}, dir)
	if got["1"] != filepath.Join(dir, "home(1).png") {
		t.Errorf("id 1 = %q, want home(1).png (case-insensitive collision)", got["1"])
	}
}

func TestAssembleQueueHappyPath(t *testing.T) {
	srv := iconAPIServer(t, 3)
	defer srv.Close()

	dir := t.TempDir()
	titles := map[string]string{"ios": "iOS", "win10": "Windows 10"}
	queue, counts, err := assembleQueue(context.Background(), srv.Client(), srv.URL,
		[]string{"ios", "win10"}, titles, dir, true, quietLogger(), nil)
	if err != nil {
		t.Fatalf("assembleQueue: %v", err)
	}
	if len(queue) != 6 {
		t.Errorf("queue length = %d, want 6 (3 icons x 2 styles)", len(queue))
	}
	if counts["ios"] != 3 || counts["win10"] != 3 {
		t.Errorf("counts = %v, want ios=3 win10=3", counts)
	}
	for _, q := range queue {
		if q.path == "" {
			t.Errorf("queued item %s has no resolved path", q.icon.ID)
		}
		if q.style != "iOS" && q.style != "Windows 10" {
			t.Errorf("queued item has unexpected style %q", q.style)
		}
	}
}

func TestAssembleQueueAbortsOnFetchFailure(t *testing.T) {
	srv := styleAwareIconServer(t, map[string]bool{"good": true}) // "bad" 500s
	defer srv.Close()

	dir := t.TempDir()
	titles := map[string]string{"good": "Good", "bad": "Bad"}
	queue, counts, err := assembleQueue(context.Background(), srv.Client(), srv.URL,
		[]string{"good", "bad"}, titles, dir, true, quietLogger(), nil)
	if err == nil {
		t.Fatal("assembleQueue = nil error, want failure when a style cannot be fetched")
	}
	if queue != nil || counts != nil {
		t.Errorf("assembleQueue returned a partial queue/counts on abort: queue=%v counts=%v", queue, counts)
	}
}

func TestAssembleQueueZeroIconsIsNotError(t *testing.T) {
	srv := iconAPIServer(t, 0)
	defer srv.Close()

	dir := t.TempDir()
	queue, counts, err := assembleQueue(context.Background(), srv.Client(), srv.URL,
		[]string{"ios"}, map[string]string{"ios": "iOS"}, dir, true, quietLogger(), nil)
	if err != nil {
		t.Fatalf("assembleQueue: %v", err)
	}
	if len(queue) != 0 {
		t.Errorf("queue length = %d, want 0", len(queue))
	}
	if counts["ios"] != 0 {
		t.Errorf("counts[ios] = %d, want 0", counts["ios"])
	}
}

func TestDownloadOneHappyPath(t *testing.T) {
	want := []byte("\x89PNG\r\n\x1a\nfake-png-bytes")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(want)
	}))
	defer srv.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "home.png")

	if ok := downloadOne(context.Background(), srv.Client(), srv.URL, Icon{ID: "1", Name: "home"}, path, 512, quietLogger()); !ok {
		t.Fatal("downloadOne = false, want true")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read downloaded file: %v", err)
	}
	if string(got) != string(want) {
		t.Errorf("file bytes = %q, want %q", got, want)
	}
}

func TestDownloadOneErrorNoFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusNotFound)
	}))
	defer srv.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "home.png")

	if ok := downloadOne(context.Background(), srv.Client(), srv.URL, Icon{ID: "1", Name: "home"}, path, 512, quietLogger()); ok {
		t.Error("downloadOne = true for 404, want false")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("file created despite 404, want no file")
	}
}

func TestDownloadOneWriteFailureRemovesPartialFile(t *testing.T) {
	// Declare more bytes than we send, then let the handler return so the
	// connection closes mid-body. The client's io.Copy fails with an unexpected
	// EOF after the file was created — the partial file must be cleaned up.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "1000")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("truncated"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "home.png")

	if ok := downloadOne(context.Background(), srv.Client(), srv.URL, Icon{ID: "1", Name: "home"}, path, 512, quietLogger()); ok {
		t.Error("downloadOne = true for a truncated body, want false")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("partial file left behind after a failed write, want it removed (err=%v)", err)
	}
}

func TestNewDownloadClient(t *testing.T) {
	c := newDownloadClient(15 * time.Second)
	// No whole-operation timeout: it would run while a request queues for a
	// connection and fail requests that hadn't started yet (one goroutine per
	// icon means every Do starts at once). Timeouts are per-phase on the transport.
	if c.Timeout != 0 {
		t.Errorf("Client.Timeout = %v, want 0 (phase timeouts live on the transport)", c.Timeout)
	}
	tr, ok := c.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("Transport is %T, want *http.Transport", c.Transport)
	}
	if tr.MaxConnsPerHost != maxConcurrentDownloads {
		t.Errorf("MaxConnsPerHost = %d, want %d", tr.MaxConnsPerHost, maxConcurrentDownloads)
	}
	if tr.MaxIdleConnsPerHost != maxConcurrentDownloads {
		t.Errorf("MaxIdleConnsPerHost = %d, want %d", tr.MaxIdleConnsPerHost, maxConcurrentDownloads)
	}
	if tr.ResponseHeaderTimeout != 15*time.Second {
		t.Errorf("ResponseHeaderTimeout = %v, want 15s", tr.ResponseHeaderTimeout)
	}
	if tr.TLSHandshakeTimeout != 15*time.Second {
		t.Errorf("TLSHandshakeTimeout = %v, want 15s", tr.TLSHandshakeTimeout)
	}
	// Non-nil TLSNextProto means HTTP/2 is disabled, which is what makes
	// MaxConnsPerHost a true concurrency cap.
	if tr.TLSNextProto == nil {
		t.Error("TLSNextProto is nil, want non-nil empty map (HTTP/2 disabled)")
	}
}

func TestDownloadAllBoundedAndComplete(t *testing.T) {
	// Concurrency is bounded by the transport's MaxConnsPerHost, not a worker
	// count. The test server is HTTP/1.1, so each in-flight request holds one
	// connection and the cap is observable.
	const total, maxConns = 50, 5
	var inFlight, maxInFlight int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		cur := atomic.AddInt32(&inFlight, 1)
		for {
			m := atomic.LoadInt32(&maxInFlight)
			if cur <= m || atomic.CompareAndSwapInt32(&maxInFlight, m, cur) {
				break
			}
		}
		time.Sleep(5 * time.Millisecond) // force overlap
		atomic.AddInt32(&inFlight, -1)
		_, _ = w.Write([]byte("png"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	queue := make([]queued, total)
	for i := range total {
		id := fmt.Sprintf("id-%d", i)
		queue[i] = queued{
			icon:  Icon{ID: id, Name: fmt.Sprintf("icon-%d", i)},
			path:  filepath.Join(dir, fmt.Sprintf("icon-%d.png", i)),
			style: "Test",
		}
	}

	client := &http.Client{Transport: &http.Transport{
		MaxConnsPerHost:     maxConns,
		MaxIdleConnsPerHost: maxConns,
	}}
	var progressCalls int32
	downloaded, failures := downloadAll(
		context.Background(), client, srv.URL, queue, 512, quietLogger(),
		func(bool) { atomic.AddInt32(&progressCalls, 1) },
	)

	if downloaded != total || len(failures) != 0 {
		t.Errorf("downloaded=%d failed=%d, want %d/0", downloaded, len(failures), total)
	}
	if progressCalls != total {
		t.Errorf("progress calls = %d, want %d", progressCalls, total)
	}
	if maxInFlight > maxConns {
		t.Errorf("max concurrent = %d, want <= %d", maxInFlight, maxConns)
	}
	if maxInFlight < 2 {
		t.Errorf("max concurrent = %d, expected some parallelism", maxInFlight)
	}
}

func TestDownloadAllIntegration(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("png"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	// Two icons share the name "home" -> resolution yields home.png, home(1).png.
	icons := []Icon{{ID: "1", Name: "home"}, {ID: "2", Name: "home"}}
	nameMap := resolveFilenames(icons, dir)
	queue := []queued{
		{icon: icons[0], path: nameMap["1"], style: "iOS"},
		{icon: icons[1], path: nameMap["2"], style: "iOS"},
	}

	downloaded, failures := downloadAll(context.Background(), srv.Client(), srv.URL, queue, 512, quietLogger(), nil)
	if downloaded != 2 || len(failures) != 0 {
		t.Fatalf("downloaded=%d failed=%d, want 2/0", downloaded, len(failures))
	}
	for _, name := range []string{"home.png", "home(1).png"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("expected file %s: %v", name, err)
		}
	}
}
