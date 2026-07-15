package fs

import (
	"os"

	"github.com/alexander-danilenko/icons8-dl/internal/application"
)

// Workspace prepares download directories and lists their existing files on the
// local filesystem.
type Workspace struct{}

var _ application.Workspace = Workspace{}

// Prepare creates dir and any missing parents with 0o755 permissions.
func (Workspace) Prepare(dir string) error {
	return os.MkdirAll(dir, 0o755)
}

// Existing returns the filenames (not subdirectories) already present in dir. A
// missing or unreadable directory yields an empty slice, matching a fresh target
// where no names are taken yet.
func (Workspace) Existing(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names
}
