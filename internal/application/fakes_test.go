package application

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alexander-danilenko/icons8-dl/internal/domain"
)

// fakeCatalog serves canned icons/style-packs and optional per-pack errors.
type fakeCatalog struct {
	icons    map[string][]domain.Icon
	packs    []domain.IconStylePack
	iconsErr map[string]error
	packsErr error
}

func (f *fakeCatalog) Icons(_ context.Context, packCode string, onPage func(count int)) ([]domain.Icon, error) {
	if err := f.iconsErr[packCode]; err != nil {
		return nil, err
	}
	ic := f.icons[packCode]
	if onPage != nil {
		onPage(len(ic))
	}
	return ic, nil
}

func (f *fakeCatalog) IconStylePacks(_ context.Context, onPage func(count int)) ([]domain.IconStylePack, error) {
	if f.packsErr != nil {
		return nil, f.packsErr
	}
	if onPage != nil {
		onPage(len(f.packs))
	}
	return f.packs, nil
}

// fakeWorkspace records prepared dirs and returns a fixed set of existing names.
type fakeWorkspace struct {
	mu         sync.Mutex
	prepared   []string
	existing   []string
	prepareErr error
}

func (w *fakeWorkspace) Prepare(dir string) error {
	if w.prepareErr != nil {
		return w.prepareErr
	}
	w.mu.Lock()
	w.prepared = append(w.prepared, dir)
	w.mu.Unlock()
	return nil
}

func (w *fakeWorkspace) Existing(string) []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.existing
}

// fakeDownloader records saved paths, can fail selected icon IDs, and tracks the
// maximum observed concurrency.
type fakeDownloader struct {
	mu        sync.Mutex
	saved     []string
	failOn    map[string]bool
	inFlight  int32
	maxFlight int32
}

func (d *fakeDownloader) Save(_ context.Context, icon domain.Icon, path string, _ int) error {
	cur := atomic.AddInt32(&d.inFlight, 1)
	for {
		m := atomic.LoadInt32(&d.maxFlight)
		if cur <= m || atomic.CompareAndSwapInt32(&d.maxFlight, m, cur) {
			break
		}
	}
	time.Sleep(time.Millisecond) // force overlap so concurrency is observable
	atomic.AddInt32(&d.inFlight, -1)

	if d.failOn[icon.ID] {
		return fmt.Errorf("save failed for %s", icon.ID)
	}
	d.mu.Lock()
	d.saved = append(d.saved, path)
	d.mu.Unlock()
	return nil
}
