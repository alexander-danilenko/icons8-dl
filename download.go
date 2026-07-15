package main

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
	"strings"
	"sync"
	"time"
)

// downloadBaseURL is the Icons8 image endpoint.
const downloadBaseURL = "https://img.icons8.com"

// maxConcurrentDownloads bounds how many icon downloads run at once. It is the
// download client's MaxConnsPerHost; because newDownloadClient disables HTTP/2,
// each in-flight request needs its own connection, so this connection cap is a
// true concurrency cap rather than a per-connection stream cap.
const maxConcurrentDownloads = 16

// maxConcurrentFetches bounds how many style icon-lists are fetched at once
// while assembling the download queue. Styles paginate independently, so this
// caps the fan-out of the fetch phase.
const maxConcurrentFetches = 8

// queued is one icon slated for download: the icon, its resolved destination
// path, and the human-readable style title. The style is carried so the
// end-of-run report can group failures by the style they came from.
type queued struct {
	icon  Icon
	path  string
	style string
}

// invalidChars are characters not allowed in filenames; each is replaced by _.
const invalidChars = `<>:"/\|?*`

// sanitizeFilename replaces filesystem-unsafe characters in an icon name.
func sanitizeFilename(name string) string {
	out := name
	for _, ch := range invalidChars {
		out = strings.ReplaceAll(out, string(ch), "_")
	}
	return out
}

// resolveFilenames maps each icon's ID to a unique destination path in dir.
//
// Existing files in dir are treated as taken (compared case-insensitively),
// and within-batch duplicates receive auto-incrementing "(n)" suffixes. Icons
// are processed in the given order, so the result is deterministic.
func resolveFilenames(icons []Icon, dir string) map[string]string {
	taken := make(map[string]bool)
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				taken[strings.ToLower(e.Name())] = true
			}
		}
	}

	result := make(map[string]string, len(icons))
	counts := make(map[string]int)

	for _, icon := range icons {
		base := sanitizeFilename(icon.Name)
		filename := base + ".png"

		if !taken[strings.ToLower(filename)] {
			result[icon.ID] = filepath.Join(dir, filename)
			taken[strings.ToLower(filename)] = true
			continue
		}

		for {
			counts[base]++
			candidate := fmt.Sprintf("%s(%d).png", base, counts[base])
			if !taken[strings.ToLower(candidate)] {
				result[icon.ID] = filepath.Join(dir, candidate)
				taken[strings.ToLower(candidate)] = true
				break
			}
		}
	}

	return result
}

// newDownloadClient returns an HTTP client tuned for downloading many icons from
// a single host. Concurrency is capped at maxConcurrentDownloads connections,
// and the same number of idle connections is kept so keep-alive connections are
// reused instead of being re-handshaked per request. HTTP/2 is disabled (a
// non-nil empty TLSNextProto) so MaxConnsPerHost bounds concurrency rather than
// letting one connection multiplex an unbounded number of streams.
//
// timeout bounds each request phase (dial, TLS handshake, waiting for response
// headers) rather than the whole operation. A whole-operation Client.Timeout
// would be wrong here: downloadAll starts one goroutine per icon, so every
// request calls Do immediately and then waits for a free connection. A
// Client.Timeout runs during that queue wait and would fail requests that simply
// hadn't started yet. Phase timeouts only start once a connection is in hand.
func newDownloadClient(timeout time.Duration) *http.Client {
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

// assembleQueue fetches every requested style's icon list concurrently and
// builds one combined download queue. Assembly is all-or-nothing: the first
// fetch or directory error cancels the remaining fetches and is returned, so a
// non-nil error means the queue must not be downloaded. A style that yields zero
// icons contributes nothing and is not an error.
//
// titles maps a style apiCode to its human title (used for the subdirectory name
// and failure grouping). The returned counts map records how many icons each
// requested style contributed, so the caller can print per-style totals in the
// requested order after assembly. onPage, when non-nil, is called with a per-page
// delta as icons stream in, to drive the concurrency-safe fetch throbber.
func assembleQueue(ctx context.Context, client *http.Client, apiBaseURL string, styles []string, titles map[string]string, baseTarget string, noCache bool, log *slog.Logger, onPage func(delta int)) ([]queued, map[string]int, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		mu       sync.Mutex
		queue    []queued
		counts   = make(map[string]int, len(styles))
		firstErr error
	)
	setErr := func(err error) {
		mu.Lock()
		if firstErr == nil {
			firstErr = err
			cancel() // stop the sibling fetches; assembly is all-or-nothing
		}
		mu.Unlock()
	}

	sem := make(chan struct{}, min(len(styles), maxConcurrentFetches))
	var wg sync.WaitGroup
	for _, style := range styles {
		wg.Add(1)
		go func(style string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return // a sibling already failed
			}

			title := style
			if t, ok := titles[style]; ok && t != "" {
				title = t
			}
			subdir := filepath.Join(baseTarget, safeStyleDir(title))
			if err := os.MkdirAll(subdir, 0o755); err != nil {
				setErr(fmt.Errorf("style %s: %w", style, err))
				return
			}

			// fetchAllIcons reports each page as a running per-style total; convert
			// it to a delta so the shared throbber can accumulate across styles.
			prev := 0
			icons, err := fetchAllIcons(ctx, client, apiBaseURL, style, noCache, log, func(count int) {
				if onPage != nil {
					onPage(count - prev)
				}
				prev = count
			})
			if err != nil {
				setErr(fmt.Errorf("style %s: %w", style, err))
				return
			}

			nameMap := resolveFilenames(icons, subdir)
			items := make([]queued, 0, len(icons))
			for _, ic := range icons {
				items = append(items, queued{icon: ic, path: nameMap[ic.ID], style: title})
			}

			mu.Lock()
			queue = append(queue, items...)
			counts[style] = len(icons)
			mu.Unlock()
		}(style)
	}
	wg.Wait()

	if firstErr != nil {
		return nil, nil, firstErr
	}
	return queue, counts, nil
}

// downloadOne fetches a single icon to path and reports success. Failures are
// logged and reported as false rather than returned as errors, matching the
// original tool's best-effort, keep-going behavior.
func downloadOne(ctx context.Context, client *http.Client, baseURL string, icon Icon, path string, size int, log *slog.Logger) bool {
	imageURL := fmt.Sprintf("%s/?size=%d&id=%s&format=png", baseURL, size, url.QueryEscape(icon.ID))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imageURL, nil)
	if err != nil {
		log.Error(fmt.Sprintf("Failed to build request for %s (%s): %v", icon.Name, icon.ID, err))
		return false
	}

	resp, err := client.Do(req)
	if err != nil {
		log.Error(fmt.Sprintf("Failed to download %s (%s): %v", icon.Name, icon.ID, err))
		return false
	}
	// Drain before closing so the keep-alive connection returns to the pool for
	// reuse (matters on early-return paths; the success path drains via io.Copy).
	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()

	if resp.StatusCode >= http.StatusBadRequest {
		log.Error(fmt.Sprintf("Failed to download %s (%s): status %s", icon.Name, icon.ID, resp.Status))
		return false
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Error(fmt.Sprintf("Failed to create directory for %s: %v", icon.Name, err))
		return false
	}

	f, err := os.Create(path)
	if err != nil {
		log.Error(fmt.Sprintf("Failed to create file for %s: %v", icon.Name, err))
		return false
	}
	defer func() { _ = f.Close() }()

	if _, err := io.Copy(f, resp.Body); err != nil {
		log.Error(fmt.Sprintf("Failed to write %s (%s): %v", icon.Name, icon.ID, err))
		// Don't leave a truncated file behind (e.g. a Ctrl+C mid-write): remove it
		// so a re-run re-downloads it instead of treating the partial as complete.
		_ = f.Close()
		_ = os.Remove(path)
		return false
	}

	log.Info(fmt.Sprintf("Downloaded: %s -> %s", icon.Name, filepath.Base(path)))
	return true
}

// downloadAll downloads every queued item concurrently, returning the number of
// successes and the items that failed. Concurrency is bounded by the client's
// transport (see newDownloadClient), not a per-call worker count: one goroutine
// is spawned per item and blocks inside the HTTP client until a connection is
// free. Every queued item carries a resolved path by construction (assembleQueue
// only appends resolved items), so there is no path-less fallback. onProgress,
// when non-nil, is called once per completed item with that item's success flag.
func downloadAll(
	ctx context.Context,
	client *http.Client,
	baseURL string,
	queue []queued,
	size int,
	log *slog.Logger,
	onProgress func(ok bool),
) (downloaded int, failures []queued) {
	type result struct {
		item queued
		ok   bool
	}
	results := make(chan result, len(queue))
	var wg sync.WaitGroup

	for _, q := range queue {
		wg.Add(1)
		go func(q queued) {
			defer wg.Done()
			results <- result{q, downloadOne(ctx, client, baseURL, q.icon, q.path, size, log)}
		}(q)
	}

	go func() {
		wg.Wait()
		close(results)
	}()

	for r := range results {
		if r.ok {
			downloaded++
		} else {
			failures = append(failures, r.item)
		}
		if onProgress != nil {
			onProgress(r.ok)
		}
	}

	return downloaded, failures
}
