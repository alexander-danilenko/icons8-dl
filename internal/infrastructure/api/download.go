package api

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/alexander-danilenko/icons8-dl/internal/application"
	"github.com/alexander-danilenko/icons8-dl/internal/domain"
)

// DefaultDownloadBaseURL is the Icons8 image endpoint.
const DefaultDownloadBaseURL = "https://img.icons8.com"

// maxConcurrentDownloads bounds how many icon downloads run at once. It is the
// download client's MaxConnsPerHost; because NewDownloadClient disables HTTP/2,
// each in-flight request needs its own connection, so this connection cap is a
// true concurrency cap rather than a per-connection stream cap.
const maxConcurrentDownloads = 16

// Downloader downloads individual icons over a tuned HTTP transport.
type Downloader struct {
	HTTP    *http.Client
	BaseURL string
	Log     *slog.Logger
}

var _ application.Downloader = (*Downloader)(nil)

// NewDownloadClient returns an HTTP client tuned for downloading many icons from
// a single host. Concurrency is capped at maxConcurrentDownloads connections,
// and the same number of idle connections is kept so keep-alive connections are
// reused instead of being re-handshaked per request. HTTP/2 is disabled (a
// non-nil empty TLSNextProto) so MaxConnsPerHost bounds concurrency rather than
// letting one connection multiplex an unbounded number of streams.
//
// timeout bounds each request phase (dial, TLS handshake, waiting for response
// headers) rather than the whole operation. A whole-operation Client.Timeout
// would be wrong here: DownloadQueue starts one goroutine per icon, so every
// request calls Do immediately and then waits for a free connection. A
// Client.Timeout runs during that queue wait and would fail requests that simply
// hadn't started yet. Phase timeouts only start once a connection is in hand.
func NewDownloadClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			MaxConnsPerHost:       maxConcurrentDownloads,
			MaxIdleConnsPerHost:   maxConcurrentDownloads,
			IdleConnTimeout:       90 * time.Second,
			DialContext:           (&net.Dialer{Timeout: timeout}).DialContext,
			TLSHandshakeTimeout:   timeout,
			ResponseHeaderTimeout: timeout,
			TLSNextProto:          map[string]func(string, *tls.Conn) http.RoundTripper{},
		},
	}
}

// Save fetches a single icon and writes it to path. Failures are logged and
// returned as an error rather than being fatal, matching the original tool's
// best-effort, keep-going behavior: the caller counts errors and continues.
func (d *Downloader) Save(ctx context.Context, icon domain.Icon, path string, size int) error {
	imageURL := fmt.Sprintf("%s/?size=%d&id=%s&format=png", d.BaseURL, size, url.QueryEscape(icon.ID))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imageURL, nil)
	if err != nil {
		d.Log.Error(fmt.Sprintf("Failed to build request for %s (%s): %v", icon.Name, icon.ID, err))
		return fmt.Errorf("building request for %s: %w", icon.ID, err)
	}

	resp, err := d.HTTP.Do(req)
	if err != nil {
		d.Log.Error(fmt.Sprintf("Failed to download %s (%s): %v", icon.Name, icon.ID, err))
		return fmt.Errorf("downloading %s: %w", icon.ID, err)
	}
	// Drain before closing so the keep-alive connection returns to the pool for
	// reuse (matters on early-return paths; the success path drains via io.Copy).
	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()

	if resp.StatusCode >= http.StatusBadRequest {
		d.Log.Error(fmt.Sprintf("Failed to download %s (%s): status %s", icon.Name, icon.ID, resp.Status))
		return fmt.Errorf("downloading %s: unexpected status %s", icon.ID, resp.Status)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		d.Log.Error(fmt.Sprintf("Failed to create directory for %s: %v", icon.Name, err))
		return fmt.Errorf("creating directory for %s: %w", icon.ID, err)
	}

	f, err := os.Create(path)
	if err != nil {
		d.Log.Error(fmt.Sprintf("Failed to create file for %s: %v", icon.Name, err))
		return fmt.Errorf("creating file for %s: %w", icon.ID, err)
	}
	defer func() { _ = f.Close() }()

	if _, err := io.Copy(f, resp.Body); err != nil {
		d.Log.Error(fmt.Sprintf("Failed to write %s (%s): %v", icon.Name, icon.ID, err))
		// Don't leave a truncated file behind (e.g. a Ctrl+C mid-write): remove it
		// so a re-run re-downloads it instead of treating the partial as complete.
		_ = f.Close()
		_ = os.Remove(path)
		return fmt.Errorf("writing %s: %w", icon.ID, err)
	}

	d.Log.Info(fmt.Sprintf("Downloaded: %s -> %s", icon.Name, filepath.Base(path)))
	return nil
}
