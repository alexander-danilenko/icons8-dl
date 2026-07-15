package application

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/alexander-danilenko/icons8-dl/internal/domain"
)

// maxConcurrentFetches bounds how many style packs are fetched at once while
// assembling the download queue. Packs paginate independently, so this caps the
// fan-out of the fetch phase.
const maxConcurrentFetches = 8

// Queued is one icon slated for download: the icon, its resolved destination
// path, and the human-readable style-pack title (carried so the failure report
// can group by pack).
type Queued struct {
	Icon domain.Icon
	Path string
	Pack string
}

// Failed is a queued item whose download did not succeed.
type Failed struct {
	Pack string
	Icon domain.Icon
}

// AssembleRequest describes the inputs to Assemble.
type AssembleRequest struct {
	Packs      []string          // requested pack codes, in order
	Titles     map[string]string // apiCode -> human title
	BaseTarget string            // absolute target directory
	Force      bool              // re-download icons whose file already exists
}

// AssembleResult is the outcome of Assemble: the combined download queue, the
// per-pack icon totals (apiCode -> count, regardless of what was skipped), and
// the number of icons omitted from the queue because their file already exists
// on disk (always zero when Force is set).
type AssembleResult struct {
	Queue   []Queued
	Counts  map[string]int
	Skipped int
}

// Assemble fetches every requested pack's icon list concurrently and builds one
// combined download queue. Icons whose resolved file already exists are skipped
// (counted in Skipped) unless req.Force is set, so a re-run resumes instead of
// re-downloading. Assembly is all-or-nothing: the first fetch or directory error
// cancels the remaining fetches and is returned, so a non-nil error means the
// queue must not be downloaded. A pack that yields zero icons contributes
// nothing and is not an error. onPage, when non-nil, receives a per-page delta
// as icons stream in, to drive the concurrency-safe fetch throbber.
func Assemble(ctx context.Context, cat Catalog, ws Workspace, req AssembleRequest, onPage func(delta int)) (AssembleResult, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		mu       sync.Mutex
		queue    []Queued
		counts   = make(map[string]int, len(req.Packs))
		skipped  int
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

	sem := make(chan struct{}, min(len(req.Packs), maxConcurrentFetches))
	var wg sync.WaitGroup
	for _, pack := range req.Packs {
		wg.Add(1)
		go func(pack string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return // a sibling already failed
			}

			title := pack
			if t, ok := req.Titles[pack]; ok && t != "" {
				title = t
			}
			subdir := filepath.Join(req.BaseTarget, domain.SafeStyleDir(title))
			if err := ws.Prepare(subdir); err != nil {
				setErr(fmt.Errorf("style %s: %w", pack, err))
				return
			}

			// Catalog reports each page as a running per-pack total; convert it to a
			// delta so the shared throbber can accumulate across packs.
			prev := 0
			icons, err := cat.Icons(ctx, pack, func(count int) {
				if onPage != nil {
					onPage(count - prev)
				}
				prev = count
			})
			if err != nil {
				setErr(fmt.Errorf("style %s: %w", pack, err))
				return
			}

			// Names are resolved from the icon batch alone (stable across runs), so
			// an icon whose file is already present can be skipped rather than
			// re-downloaded under a new suffix. Force disables the skip.
			nameMap := domain.ResolveNames(icons)
			taken := make(map[string]bool)
			if !req.Force {
				for _, name := range ws.Existing(subdir) {
					taken[strings.ToLower(name)] = true
				}
			}
			items := make([]Queued, 0, len(icons))
			skip := 0
			for _, ic := range icons {
				name := nameMap[ic.ID]
				if taken[strings.ToLower(name)] {
					skip++
					continue
				}
				items = append(items, Queued{Icon: ic, Path: filepath.Join(subdir, name), Pack: title})
			}

			mu.Lock()
			queue = append(queue, items...)
			counts[pack] = len(icons)
			skipped += skip
			mu.Unlock()
		}(pack)
	}
	wg.Wait()

	if firstErr != nil {
		return AssembleResult{}, firstErr
	}
	return AssembleResult{Queue: queue, Counts: counts, Skipped: skipped}, nil
}

// DownloadQueue downloads every queued item concurrently, returning the number
// of successes and the items that failed. Concurrency is bounded by the
// Downloader's transport (one goroutine per item blocks until a connection is
// free), not by a worker count here. onProgress, when non-nil, is called once
// per completed item with its success flag.
func DownloadQueue(ctx context.Context, dl Downloader, queue []Queued, size int, onProgress func(ok bool)) (downloaded int, failures []Failed) {
	type result struct {
		item Queued
		ok   bool
	}
	results := make(chan result, len(queue))
	var wg sync.WaitGroup

	for _, q := range queue {
		wg.Add(1)
		go func(q Queued) {
			defer wg.Done()
			err := dl.Save(ctx, q.Icon, q.Path, size)
			results <- result{q, err == nil}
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
			failures = append(failures, Failed{Pack: r.item.Pack, Icon: r.item.Icon})
		}
		if onProgress != nil {
			onProgress(r.ok)
		}
	}

	return downloaded, failures
}
