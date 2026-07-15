package api

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/alexander-danilenko/icons8-dl/internal/domain"
)

// quietLogger drops all records; the adapters require a non-nil logger.
func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// iconPager serves a paginated icon list: `full` full pages of domain.PageSize
// icons followed by a final short page of `tail` icons. It counts requests.
func iconPager(t *testing.T, full, tail int, hits *int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(hits, 1)
		off, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		page := off / domain.PageSize
		n := tail
		if page < full {
			n = domain.PageSize
		}
		icons := make([]domain.Icon, n)
		for i := range n {
			id := fmt.Sprintf("id-%d-%d", page, i)
			icons[i] = domain.Icon{ID: id, Name: id}
		}
		_ = json.NewEncoder(w).Encode(domain.IconResponse{Success: true, Icons: icons})
	}))
}

// testCatalog builds a Catalog pointed at srv with caching disabled.
func testCatalog(srv *httptest.Server) *Catalog {
	return &Catalog{
		HTTP:              srv.Client(),
		IconsBaseURL:      srv.URL,
		StylePacksBaseURL: srv.URL,
		NoCache:           true,
		Log:               quietLogger(),
	}
}
