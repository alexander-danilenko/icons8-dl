package application

import (
	"context"

	"github.com/alexander-danilenko/icons8-dl/internal/domain"
)

// Catalog fetches icons and style packs from the Icons8 catalog. onPage, when
// non-nil, is called after each fetched page with the running count, to drive a
// progress indicator. Implemented by infrastructure/api.Catalog.
type Catalog interface {
	Icons(ctx context.Context, packCode string, onPage func(count int)) ([]domain.Icon, error)
	IconStylePacks(ctx context.Context, onPage func(count int)) ([]domain.IconStylePack, error)
}

// Downloader saves a single icon to a filesystem path at the given pixel size.
// A non-nil error reports a failed download. Implemented by
// infrastructure/api.Downloader.
type Downloader interface {
	Save(ctx context.Context, icon domain.Icon, path string, size int) error
}

// Workspace prepares download directories and lists the filenames already
// present in them. Implemented by infrastructure/fs.Workspace.
type Workspace interface {
	Prepare(dir string) error
	Existing(dir string) []string
}
