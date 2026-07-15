package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/alexander-danilenko/icons8-dl/internal/application"
	"github.com/alexander-danilenko/icons8-dl/internal/domain"
)

// Default Icons8 website API endpoints.
const (
	// DefaultIconsBaseURL is the icon-list endpoint.
	DefaultIconsBaseURL = "https://api-icons.icons8.com/siteApi/icons/v1/latest"
	// DefaultStylePacksBaseURL is the style-packs endpoint (Icons8 calls it
	// "platforms" on the wire; the value is unchanged by the domain rename).
	DefaultStylePacksBaseURL = "https://api-icons.icons8.com/siteApi/platforms/v1"
)

// Catalog fetches icons and style packs from the Icons8 HTTP API, using the
// on-disk response cache unless NoCache is set.
type Catalog struct {
	HTTP              *http.Client
	IconsBaseURL      string
	StylePacksBaseURL string
	NoCache           bool
	Log               *slog.Logger
}

var _ application.Catalog = (*Catalog)(nil)

// iconsPageURL builds the icon-list request URL for a given offset and style
// filter. The query is encoded with url.Values (keys sorted); this URL doubles
// as the cache key.
func iconsPageURL(baseURL string, offset int, style string) string {
	v := url.Values{}
	v.Set("amount", strconv.Itoa(domain.PageSize))
	v.Set("offset", strconv.Itoa(offset))
	v.Set("ai", "true")
	v.Set("language", "en-US")
	v.Set("sortBy", "mostDownloaded")
	if style != "" {
		v.Set("style", style)
	}
	return baseURL + "?" + v.Encode()
}

// stylePacksPageURL builds the style-packs request URL for a 1-based page.
//
// The commas separating the "select" fields are emitted literally rather than
// percent-encoded: a comma is an RFC 3986 sub-delim, valid unencoded in a query,
// and the endpoint parses "%2C" and "," identically. url.Values.Encode always
// escapes commas, so we unescape them back afterward.
func stylePacksPageURL(baseURL string, page int) string {
	v := url.Values{}
	v.Set("select", "apiCode,title,totalIcons")
	v.Set("limit", strconv.Itoa(domain.StylePackPageSize))
	v.Set("sort", "lastIconsUploaded")
	v.Set("page", strconv.Itoa(page))
	return baseURL + "?" + strings.ReplaceAll(v.Encode(), "%2C", ",")
}

// Icons collects every icon for packCode across all pages. The pagination
// termination rules are load-bearing: stop when the response is not successful,
// when a page is empty, or when a page returns fewer than domain.PageSize icons.
// onPage, when non-nil, is called after each page with the running icon count.
func (c *Catalog) Icons(ctx context.Context, packCode string, onPage func(count int)) ([]domain.Icon, error) {
	var all []domain.Icon

	for offset := 0; ; offset += domain.PageSize {
		fullURL := iconsPageURL(c.IconsBaseURL, offset, packCode)

		body, err := c.fetchPage(ctx, fullURL)
		if err != nil {
			return nil, err
		}

		var page domain.IconResponse
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, fmt.Errorf("decoding API response at offset %d: %w", offset, err)
		}

		if !page.Success {
			c.Log.Warn(fmt.Sprintf("API returned non-success response at offset %d", offset))
			break
		}
		if len(page.Icons) == 0 {
			c.Log.Info(fmt.Sprintf("No more icons found at offset %d", offset))
			break
		}

		all = append(all, page.Icons...)
		if onPage != nil {
			onPage(len(all))
		}

		if domain.IsShortPage(len(page.Icons)) {
			break
		}
	}

	return all, nil
}

// IconStylePacks collects every style pack across all pages, de-duplicating by
// APICode. The endpoint's lastIconsUploaded ordering shifts between requests, so
// the same APICode can appear on more than one page; first-seen order is kept.
// onPage, when non-nil, is called after each page with the running pack count.
func (c *Catalog) IconStylePacks(ctx context.Context, onPage func(count int)) ([]domain.IconStylePack, error) {
	var all []domain.IconStylePack
	seen := make(map[string]bool)

	for page := 1; ; page++ {
		fullURL := stylePacksPageURL(c.StylePacksBaseURL, page)

		body, err := c.fetchPage(ctx, fullURL)
		if err != nil {
			return nil, err
		}

		var resp domain.IconStylePackResponse
		if err := json.Unmarshal(body, &resp); err != nil {
			return nil, fmt.Errorf("decoding style-packs response at page %d: %w", page, err)
		}

		if !resp.Success {
			c.Log.Warn(fmt.Sprintf("Style-packs API returned non-success response at page %d", page))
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

		// A page that adds no new packs means the listing is exhausted. This also
		// guarantees termination if the server omits Pages (0) and keeps repeating
		// a full page of duplicates.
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
func (c *Catalog) fetchPage(ctx context.Context, fullURL string) ([]byte, error) {
	if !c.NoCache {
		if cached, ok := cacheRead(fullURL); ok {
			c.Log.Info("API request (cache hit): " + fullURL)
			return cached, nil
		}
		c.Log.Info("API request (cache miss): " + fullURL)
	} else {
		c.Log.Info("API request: " + fullURL)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return nil, fmt.Errorf("building request: %w", err)
	}

	resp, err := c.HTTP.Do(req)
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

	if !c.NoCache {
		if err := cacheWrite(fullURL, body); err != nil {
			c.Log.Warn(fmt.Sprintf("Failed to write cache for %s: %v", fullURL, err))
		}
	}

	return body, nil
}
