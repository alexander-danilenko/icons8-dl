package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Icon is a single icon entry from the Icons8 API.
type Icon struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// IconResponse is one page of the icon-list endpoint response.
type IconResponse struct {
	Success bool   `json:"success"`
	Icons   []Icon `json:"icons"`
}

// Platform is a single downloadable icon style (Icons8 calls these
// "platforms"). APICode is the value passed as the icon-list "style" query
// parameter; Title is the human-readable name used for the download directory.
type Platform struct {
	APICode    string `json:"apiCode"`
	Title      string `json:"title"`
	TotalIcons int    `json:"totalIcons"`
}

// PlatformResponse is one page of the platforms endpoint response. Only the
// fields the tool reads are declared; encoding/json ignores the rest.
type PlatformResponse struct {
	Success bool       `json:"success"`
	Docs    []Platform `json:"docs"`
	Pages   int        `json:"pages"`
}

// Icons8 website API endpoints.
const (
	// defaultBaseURL is the icon-list endpoint.
	defaultBaseURL = "https://api-icons.icons8.com/siteApi/icons/v1/latest"
	// defaultPlatformsBaseURL is the platforms (styles) endpoint.
	defaultPlatformsBaseURL = "https://api-icons.icons8.com/siteApi/platforms/v1"
	// pageSize is the number of icons requested per icon-list page.
	pageSize = 100
	// platformPageSize is the number of platforms requested per platforms page.
	platformPageSize = 50
)

// cacheDirName is the cache subdirectory created inside the system temp dir.
const cacheDirName = "icons8"

// iconsPageURL builds the icon-list request URL for a given offset and style
// filter. The query is encoded with url.Values (keys sorted); this URL doubles
// as the cache key.
func iconsPageURL(baseURL string, offset int, style string) string {
	v := url.Values{}
	v.Set("amount", strconv.Itoa(pageSize))
	v.Set("offset", strconv.Itoa(offset))
	v.Set("ai", "true")
	v.Set("language", "en-US")
	v.Set("sortBy", "mostDownloaded")
	if style != "" {
		v.Set("style", style)
	}
	return baseURL + "?" + v.Encode()
}

// platformsPageURL builds the platforms request URL for a 1-based page.
//
// The commas separating the "select" fields are emitted literally rather than
// percent-encoded: a comma is an RFC 3986 sub-delim, valid unencoded in a query,
// and the endpoint parses "%2C" and "," identically. url.Values.Encode always
// escapes commas, so we unescape them back afterward.
func platformsPageURL(baseURL string, page int) string {
	v := url.Values{}
	v.Set("select", "apiCode,title,totalIcons")
	v.Set("limit", strconv.Itoa(platformPageSize))
	v.Set("sort", "lastIconsUploaded")
	v.Set("page", strconv.Itoa(page))
	return baseURL + "?" + strings.ReplaceAll(v.Encode(), "%2C", ",")
}

// fetchAllIcons collects every icon for the given style across all pages. The
// pagination termination rules mirror the original Python tool exactly and are
// load-bearing: stop when the response is not successful, when a page is empty,
// or when a page returns fewer than pageSize icons. onPage, when non-nil, is
// called after each page with the running icon count, to drive fetch progress.
func fetchAllIcons(ctx context.Context, client *http.Client, baseURL, style string, noCache bool, log *slog.Logger, onPage func(count int)) ([]Icon, error) {
	var all []Icon

	for offset := 0; ; offset += pageSize {
		fullURL := iconsPageURL(baseURL, offset, style)

		body, err := fetchPage(ctx, client, fullURL, noCache, log)
		if err != nil {
			return nil, err
		}

		var page IconResponse
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, fmt.Errorf("decoding API response at offset %d: %w", offset, err)
		}

		if !page.Success {
			log.Warn(fmt.Sprintf("API returned non-success response at offset %d", offset))
			break
		}
		if len(page.Icons) == 0 {
			log.Info(fmt.Sprintf("No more icons found at offset %d", offset))
			break
		}

		all = append(all, page.Icons...)
		if onPage != nil {
			onPage(len(all))
		}

		// A short page means we've reached the end.
		if len(page.Icons) < pageSize {
			break
		}
	}

	return all, nil
}

// fetchAllPlatforms collects every platform across all pages, de-duplicating by
// apiCode. The endpoint's lastIconsUploaded ordering shifts between requests, so
// the same apiCode can appear on more than one page; first-seen order is kept.
// onPage, when non-nil, is called after each page with the running platform
// count, to drive fetch progress.
func fetchAllPlatforms(ctx context.Context, client *http.Client, baseURL string, noCache bool, log *slog.Logger, onPage func(count int)) ([]Platform, error) {
	var all []Platform
	seen := make(map[string]bool)

	for page := 1; ; page++ {
		fullURL := platformsPageURL(baseURL, page)

		body, err := fetchPage(ctx, client, fullURL, noCache, log)
		if err != nil {
			return nil, err
		}

		var resp PlatformResponse
		if err := json.Unmarshal(body, &resp); err != nil {
			return nil, fmt.Errorf("decoding platforms response at page %d: %w", page, err)
		}

		if !resp.Success {
			log.Warn(fmt.Sprintf("Platforms API returned non-success response at page %d", page))
			break
		}
		if len(resp.Docs) == 0 {
			break
		}

		before := len(all)
		for _, p := range resp.Docs {
			if seen[p.APICode] {
				continue
			}
			seen[p.APICode] = true
			all = append(all, p)
		}
		if onPage != nil {
			onPage(len(all))
		}

		// A page that adds no new platforms means the listing is exhausted. This
		// also guarantees termination if the server omits Pages (0) and keeps
		// repeating a full page of duplicates.
		if len(all) == before {
			break
		}

		// The response reports the total page count; stop once we've read it.
		if resp.Pages > 0 && page >= resp.Pages {
			break
		}
	}

	return all, nil
}

// fetchPage returns the raw JSON body for a page, from cache when available and
// caching is enabled. Cache read/write errors are non-fatal: a miss or a corrupt
// entry falls back to the network rather than failing the run.
func fetchPage(ctx context.Context, client *http.Client, fullURL string, noCache bool, log *slog.Logger) ([]byte, error) {
	if !noCache {
		if cached, ok := cacheRead(fullURL); ok {
			log.Info("API request (cache hit): " + fullURL)
			return cached, nil
		}
		log.Info("API request (cache miss): " + fullURL)
	} else {
		log.Info("API request: " + fullURL)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return nil, fmt.Errorf("building request: %w", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching icons: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("fetching icons: unexpected status %s", resp.Status)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading response body: %w", err)
	}

	if !noCache {
		if err := cacheWrite(fullURL, body); err != nil {
			log.Warn(fmt.Sprintf("Failed to write cache for %s: %v", fullURL, err))
		}
	}

	return body, nil
}

// cacheDir is the on-disk cache root: <system-temp>/
func cacheDir() string {
	return filepath.Join(os.TempDir(), cacheDirName)
}

// cachePath returns the on-disk path of the cache entry for url, keyed by the
// hex SHA-256 of the full request URL.
func cachePath(rawURL string) string {
	sum := sha256.Sum256([]byte(rawURL))
	return filepath.Join(cacheDir(), hex.EncodeToString(sum[:])+".json")
}

// cacheRead returns the cached response bytes for url and true on a cache hit. A
// missing file or a corrupt (non-JSON) entry is reported as a miss so the caller
// re-fetches instead of erroring.
func cacheRead(rawURL string) ([]byte, bool) {
	data, err := os.ReadFile(cachePath(rawURL))
	if err != nil {
		return nil, false
	}
	if !json.Valid(data) {
		return nil, false
	}
	return data, true
}

// cacheWrite stores body as pretty-printed JSON for url. Any error is returned so
// the caller can log it; caching failures are never fatal to a run.
func cacheWrite(rawURL string, body []byte) error {
	if err := os.MkdirAll(cacheDir(), 0o755); err != nil {
		return err
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, body, "", "  "); err != nil {
		return err
	}
	return os.WriteFile(cachePath(rawURL), pretty.Bytes(), 0o644)
}
