package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alexander-danilenko/icons8-dl/internal/domain"
)

func testDownloader(srv *httptest.Server) *Downloader {
	return &Downloader{HTTP: srv.Client(), BaseURL: srv.URL, Log: quietLogger()}
}

func TestSaveHappyPath(t *testing.T) {
	want := []byte("\x89PNG\r\n\x1a\nfake-png-bytes")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(want)
	}))
	defer srv.Close()

	path := filepath.Join(t.TempDir(), "home.png")
	if err := testDownloader(srv).Save(context.Background(), domain.Icon{ID: "1", Name: "home"}, path, 512); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read downloaded file: %v", err)
	}
	if string(got) != string(want) {
		t.Errorf("file bytes = %q, want %q", got, want)
	}
}

func TestSaveErrorNoFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusNotFound)
	}))
	defer srv.Close()

	path := filepath.Join(t.TempDir(), "home.png")
	if err := testDownloader(srv).Save(context.Background(), domain.Icon{ID: "1", Name: "home"}, path, 512); err == nil {
		t.Error("Save = nil error for 404, want an error")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("file created despite 404, want no file")
	}
}

func TestSaveWriteFailureRemovesPartialFile(t *testing.T) {
	// Declare more bytes than we send so the client's io.Copy fails after the
	// file was created — the partial file must be cleaned up.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "1000")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("truncated"))
	}))
	defer srv.Close()

	path := filepath.Join(t.TempDir(), "home.png")
	if err := testDownloader(srv).Save(context.Background(), domain.Icon{ID: "1", Name: "home"}, path, 512); err == nil {
		t.Error("Save = nil error for a truncated body, want an error")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("partial file left behind after a failed write, want it removed (err=%v)", err)
	}
}

func TestNewDownloadClient(t *testing.T) {
	c := NewDownloadClient(15 * time.Second)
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
	if tr.TLSNextProto == nil {
		t.Error("TLSNextProto is nil, want non-nil empty map (HTTP/2 disabled)")
	}
}

// TestSaveTransportBoundsConcurrency proves the download transport, not any
// per-call worker count, bounds concurrency: with MaxConnsPerHost=5 and HTTP/1.1,
// no more than 5 Save calls are ever in flight against the server at once.
func TestSaveTransportBoundsConcurrency(t *testing.T) {
	const total, maxConns = 40, 5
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
	client := &http.Client{Transport: &http.Transport{
		MaxConnsPerHost:     maxConns,
		MaxIdleConnsPerHost: maxConns,
	}}
	d := &Downloader{HTTP: client, BaseURL: srv.URL, Log: quietLogger()}

	var wg sync.WaitGroup
	var failures int32
	for i := range total {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			path := filepath.Join(dir, strconv.Itoa(i)+".png")
			if err := d.Save(context.Background(), domain.Icon{ID: strconv.Itoa(i), Name: "x"}, path, 512); err != nil {
				atomic.AddInt32(&failures, 1)
			}
		}(i)
	}
	wg.Wait()

	if failures != 0 {
		t.Errorf("failures = %d, want 0", failures)
	}
	if maxInFlight > maxConns {
		t.Errorf("max concurrent = %d, want <= %d", maxInFlight, maxConns)
	}
	if maxInFlight < 2 {
		t.Errorf("max concurrent = %d, expected some parallelism", maxInFlight)
	}
}
