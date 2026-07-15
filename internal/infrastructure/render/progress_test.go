package render

import (
	"bytes"
	"sync"
	"testing"
)

func TestProgressBarCountsToTotal(t *testing.T) {
	bar := NewProgressBar(&bytes.Buffer{}, 5)
	for range 5 {
		bar.Add(true)
	}
	if bar.current != 5 {
		t.Errorf("current = %d, want 5", bar.current)
	}
}

func TestProgressBarTracksSuccessAndFailure(t *testing.T) {
	bar := NewProgressBar(&bytes.Buffer{}, 5)
	bar.Add(true)
	bar.Add(false)
	bar.Add(true)
	bar.Add(true)
	bar.Add(false)
	if bar.succeeded != 3 {
		t.Errorf("succeeded = %d, want 3", bar.succeeded)
	}
	if bar.failed != 2 {
		t.Errorf("failed = %d, want 2", bar.failed)
	}
	if bar.current != bar.succeeded+bar.failed {
		t.Errorf("current = %d, want succeeded+failed = %d", bar.current, bar.succeeded+bar.failed)
	}
}

func TestProgressBarSilentOnNonTerminal(t *testing.T) {
	var buf bytes.Buffer
	bar := NewProgressBar(&buf, 3)
	bar.Add(true)
	bar.Add(false)
	bar.Finish()
	if buf.Len() != 0 {
		t.Errorf("progress bar wrote to a non-terminal, want silent:\n%q", buf.String())
	}
}

func TestProgressBarConcurrentAddIsRaceClean(t *testing.T) {
	bar := NewProgressBar(&bytes.Buffer{}, 100)
	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() { bar.Add(true) })
	}
	wg.Wait()
	if bar.current != 100 {
		t.Errorf("current = %d, want 100", bar.current)
	}
}

func TestThrobberCountsTicks(t *testing.T) {
	th := NewThrobber(&bytes.Buffer{}, "Fetching icons...")
	for range 13 {
		th.Step(100)
	}
	if th.tick != 13 {
		t.Errorf("tick = %d, want 13", th.tick)
	}
}

func TestThrobberAddPageAccumulatesConcurrently(t *testing.T) {
	th := NewThrobber(&bytes.Buffer{}, "Fetching icons...")
	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() { th.AddPage(1) })
	}
	wg.Wait()
	if th.total != 100 {
		t.Errorf("total = %d, want 100", th.total)
	}
	if th.tick != 100 {
		t.Errorf("tick = %d, want 100", th.tick)
	}
}

func TestThrobberSilentOnNonTerminal(t *testing.T) {
	var buf bytes.Buffer
	th := NewThrobber(&buf, "Fetching icons...")
	th.Step(100)
	th.Step(200)
	th.Stop()
	if buf.Len() != 0 {
		t.Errorf("throbber wrote to a non-terminal, want silent:\n%q", buf.String())
	}
}
