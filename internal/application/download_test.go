package application

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/alexander-danilenko/icons8-dl/internal/domain"
)

func TestAssembleHappyPath(t *testing.T) {
	cat := &fakeCatalog{icons: map[string][]domain.Icon{
		"ios":   {{ID: "1", Name: "home"}, {ID: "2", Name: "settings"}, {ID: "3", Name: "user"}},
		"win10": {{ID: "4", Name: "home"}, {ID: "5", Name: "settings"}, {ID: "6", Name: "user"}},
	}}
	ws := &fakeWorkspace{}
	req := AssembleRequest{
		Packs:      []string{"ios", "win10"},
		Titles:     map[string]string{"ios": "iOS", "win10": "Windows 10"},
		BaseTarget: "/tmp/out",
	}
	var pageTotal int32
	queue, counts, err := Assemble(context.Background(), cat, ws, req, func(delta int) {
		atomic.AddInt32(&pageTotal, int32(delta))
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if len(queue) != 6 {
		t.Errorf("queue length = %d, want 6", len(queue))
	}
	if counts["ios"] != 3 || counts["win10"] != 3 {
		t.Errorf("counts = %v, want ios=3 win10=3", counts)
	}
	if pageTotal != 6 {
		t.Errorf("onPage delta sum = %d, want 6", pageTotal)
	}
	for _, q := range queue {
		if q.Path == "" {
			t.Errorf("queued %s has no path", q.Icon.ID)
		}
		if q.Pack != "iOS" && q.Pack != "Windows 10" {
			t.Errorf("queued item has unexpected pack %q", q.Pack)
		}
	}
}

func TestAssembleResolvesFilenamesWithinPack(t *testing.T) {
	cat := &fakeCatalog{icons: map[string][]domain.Icon{
		"ios": {{ID: "1", Name: "home"}, {ID: "2", Name: "home"}},
	}}
	ws := &fakeWorkspace{}
	req := AssembleRequest{Packs: []string{"ios"}, Titles: map[string]string{"ios": "iOS"}, BaseTarget: "/tmp/out"}
	queue, _, err := Assemble(context.Background(), cat, ws, req, nil)
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	got := map[string]string{}
	for _, q := range queue {
		got[q.Icon.ID] = filepath.Base(q.Path)
	}
	if got["1"] != "home.png" || got["2"] != "home(1).png" {
		t.Errorf("resolved names = %v, want home.png / home(1).png", got)
	}
	// Path is under <base>/<SafeStyleDir(title)>.
	want := filepath.Join("/tmp/out", "iOS", "home.png")
	if queue[0].Path != want && queue[1].Path != want {
		t.Errorf("no queued path equals %q (paths: %q, %q)", want, queue[0].Path, queue[1].Path)
	}
}

func TestAssembleHonorsExistingNames(t *testing.T) {
	cat := &fakeCatalog{icons: map[string][]domain.Icon{"ios": {{ID: "1", Name: "home"}}}}
	ws := &fakeWorkspace{existing: []string{"home.png"}}
	req := AssembleRequest{Packs: []string{"ios"}, Titles: map[string]string{"ios": "iOS"}, BaseTarget: "/tmp/out"}
	queue, _, err := Assemble(context.Background(), cat, ws, req, nil)
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if got := filepath.Base(queue[0].Path); got != "home(1).png" {
		t.Errorf("resolved name = %q, want home(1).png (existing home.png taken)", got)
	}
}

func TestAssembleAbortsOnFetchError(t *testing.T) {
	cat := &fakeCatalog{
		icons:    map[string][]domain.Icon{"good": {{ID: "1", Name: "home"}}},
		iconsErr: map[string]error{"bad": errors.New("boom")},
	}
	ws := &fakeWorkspace{}
	req := AssembleRequest{Packs: []string{"good", "bad"}, BaseTarget: "/tmp/out"}
	queue, counts, err := Assemble(context.Background(), cat, ws, req, nil)
	if err == nil {
		t.Fatal("Assemble = nil error, want failure when a pack cannot be fetched")
	}
	if queue != nil || counts != nil {
		t.Errorf("partial queue/counts on abort: queue=%v counts=%v", queue, counts)
	}
}

func TestAssembleAbortsOnPrepareError(t *testing.T) {
	cat := &fakeCatalog{icons: map[string][]domain.Icon{"ios": {{ID: "1", Name: "home"}}}}
	ws := &fakeWorkspace{prepareErr: errors.New("mkdir denied")}
	req := AssembleRequest{Packs: []string{"ios"}, BaseTarget: "/tmp/out"}
	_, _, err := Assemble(context.Background(), cat, ws, req, nil)
	if err == nil {
		t.Fatal("Assemble = nil error, want failure when Prepare fails")
	}
}

// orderedWorkspace records the sequence of Prepare/Existing calls so a test can
// lock in that a subdir is created before it is scanned for taken names.
type orderedWorkspace struct {
	mu    sync.Mutex
	calls []string
}

func (w *orderedWorkspace) Prepare(dir string) error {
	w.mu.Lock()
	w.calls = append(w.calls, "prepare:"+dir)
	w.mu.Unlock()
	return nil
}

func (w *orderedWorkspace) Existing(dir string) []string {
	w.mu.Lock()
	w.calls = append(w.calls, "existing:"+dir)
	w.mu.Unlock()
	return nil
}

// TestAssemblePreparesBeforeExisting locks the ordering invariant the pure
// ResolveNames split depends on: the subdir must be created (Prepare) before it
// is scanned for taken names (Existing), so a fresh subdir reads empty exactly
// as the old inline os.ReadDir did.
func TestAssemblePreparesBeforeExisting(t *testing.T) {
	cat := &fakeCatalog{icons: map[string][]domain.Icon{"ios": {{ID: "1", Name: "home"}}}}
	ws := &orderedWorkspace{}
	req := AssembleRequest{Packs: []string{"ios"}, Titles: map[string]string{"ios": "iOS"}, BaseTarget: "/tmp/out"}
	if _, _, err := Assemble(context.Background(), cat, ws, req, nil); err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	subdir := filepath.Join("/tmp/out", "iOS")
	want := []string{"prepare:" + subdir, "existing:" + subdir}
	if len(ws.calls) != 2 || ws.calls[0] != want[0] || ws.calls[1] != want[1] {
		t.Errorf("call order = %v, want %v (Prepare must precede Existing on the subdir)", ws.calls, want)
	}
}

func TestAssembleZeroIconsIsNotError(t *testing.T) {
	cat := &fakeCatalog{icons: map[string][]domain.Icon{"ios": {}}}
	ws := &fakeWorkspace{}
	req := AssembleRequest{Packs: []string{"ios"}, Titles: map[string]string{"ios": "iOS"}, BaseTarget: "/tmp/out"}
	queue, counts, err := Assemble(context.Background(), cat, ws, req, nil)
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if len(queue) != 0 || counts["ios"] != 0 {
		t.Errorf("queue=%d counts[ios]=%d, want 0/0", len(queue), counts["ios"])
	}
}

func TestDownloadQueueAllSucceed(t *testing.T) {
	queue := make([]Queued, 50)
	for i := range queue {
		queue[i] = Queued{Icon: domain.Icon{ID: string(rune(i)), Name: "x"}, Path: "/tmp/x", Pack: "Test"}
	}
	dl := &fakeDownloader{}
	var progress int32
	downloaded, failures := DownloadQueue(context.Background(), dl, queue, 512, func(bool) {
		atomic.AddInt32(&progress, 1)
	})
	if downloaded != 50 || len(failures) != 0 {
		t.Errorf("downloaded=%d failed=%d, want 50/0", downloaded, len(failures))
	}
	if progress != 50 {
		t.Errorf("progress calls = %d, want 50", progress)
	}
	if dl.maxFlight < 2 {
		t.Errorf("max concurrency = %d, expected parallelism", dl.maxFlight)
	}
}

func TestDownloadQueueCollectsFailures(t *testing.T) {
	queue := []Queued{
		{Icon: domain.Icon{ID: "1", Name: "home"}, Path: "/tmp/a", Pack: "iOS"},
		{Icon: domain.Icon{ID: "2", Name: "settings"}, Path: "/tmp/b", Pack: "iOS"},
		{Icon: domain.Icon{ID: "3", Name: "user"}, Path: "/tmp/c", Pack: "iOS"},
	}
	dl := &fakeDownloader{failOn: map[string]bool{"2": true}}
	downloaded, failures := DownloadQueue(context.Background(), dl, queue, 512, nil)
	if downloaded != 2 || len(failures) != 1 {
		t.Fatalf("downloaded=%d failed=%d, want 2/1", downloaded, len(failures))
	}
	if failures[0].Icon.ID != "2" || failures[0].Pack != "iOS" {
		t.Errorf("failure = %+v, want icon 2 / iOS", failures[0])
	}
}
