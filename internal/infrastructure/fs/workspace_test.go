package fs

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPrepareCreatesNestedDir(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "a", "b", "c")
	if err := (Workspace{}).Prepare(dir); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		t.Fatalf("expected %s to be a directory (err=%v)", dir, err)
	}
}

func TestExistingReturnsFilenamesNotDirs(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "home.png"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.png"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "subdir"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := (Workspace{}).Existing(dir)
	slices.Sort(got)
	want := []string{"home.png", "settings.png"}
	if !slices.Equal(got, want) {
		t.Errorf("Existing = %v, want %v (subdirectories excluded)", got, want)
	}
}

func TestExistingMissingDirIsEmpty(t *testing.T) {
	got := (Workspace{}).Existing(filepath.Join(t.TempDir(), "does-not-exist"))
	if len(got) != 0 {
		t.Errorf("Existing(missing) = %v, want empty", got)
	}
}
