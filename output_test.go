package main

import (
	"bytes"
	"strings"
	"sync"
	"testing"
)

func TestProgressBarCountsToTotal(t *testing.T) {
	bar := newProgressBar(&bytes.Buffer{}, 5)
	for range 5 {
		bar.add(true)
	}
	if bar.current != 5 {
		t.Errorf("current = %d, want 5", bar.current)
	}
}

func TestProgressBarTracksSuccessAndFailure(t *testing.T) {
	bar := newProgressBar(&bytes.Buffer{}, 5)
	bar.add(true)
	bar.add(false)
	bar.add(true)
	bar.add(true)
	bar.add(false)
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
	// A bytes.Buffer is not a *os.File, so the bar must draw nothing.
	var buf bytes.Buffer
	bar := newProgressBar(&buf, 3)
	bar.add(true)
	bar.add(false)
	bar.finish()
	if buf.Len() != 0 {
		t.Errorf("progress bar wrote to a non-terminal, want silent:\n%q", buf.String())
	}
}

func TestProgressBarConcurrentAddIsRaceClean(t *testing.T) {
	bar := newProgressBar(&bytes.Buffer{}, 100)
	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() { bar.add(true) })
	}
	wg.Wait()
	if bar.current != 100 {
		t.Errorf("current = %d, want 100", bar.current)
	}
}

func TestThrobberCountsTicks(t *testing.T) {
	th := newThrobber(&bytes.Buffer{}, "Fetching icons...")
	for range 13 {
		th.step(100)
	}
	if th.tick != 13 {
		t.Errorf("tick = %d, want 13", th.tick)
	}
}

func TestThrobberAddPageAccumulatesConcurrently(t *testing.T) {
	// addPage must be safe to call from many goroutines at once (the concurrent
	// fetch phase drives one throbber from every style) and accumulate a correct
	// cumulative total. Run under -race to catch unsynchronized access.
	th := newThrobber(&bytes.Buffer{}, "Fetching icons...")
	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() { th.addPage(1) })
	}
	wg.Wait()
	if th.total != 100 {
		t.Errorf("total = %d, want 100", th.total)
	}
	if th.tick != 100 {
		t.Errorf("tick = %d, want 100", th.tick)
	}
}

func TestPrintFailuresGroupedByStyle(t *testing.T) {
	var buf bytes.Buffer
	// Passed in completion order (search before home) to prove the report sorts
	// within a group rather than echoing arrival order.
	failures := []queued{
		{icon: Icon{ID: "id-3", Name: "search"}, style: "iOS"},
		{icon: Icon{ID: "id-2", Name: "settings"}, style: "Windows 10"},
		{icon: Icon{ID: "id-1", Name: "home"}, style: "iOS"},
	}
	printFailures(&buf, failures, []string{"iOS", "Windows 10"})
	out := buf.String()

	for _, want := range []string{"Failed downloads (3):", "iOS:", "home (id-1)", "search (id-3)", "Windows 10:", "settings (id-2)"} {
		if !strings.Contains(out, want) {
			t.Errorf("report missing %q\n---\n%s", want, out)
		}
	}
	// Group order follows styleOrder: iOS before Windows 10.
	if strings.Index(out, "iOS:") > strings.Index(out, "Windows 10:") {
		t.Errorf("groups not in requested order:\n%s", out)
	}
	// Within the iOS group, icons are name-sorted: "home" before "search".
	if strings.Index(out, "home (id-1)") > strings.Index(out, "search (id-3)") {
		t.Errorf("within-group icons not name-sorted:\n%s", out)
	}
	// Plain ASCII only — no ANSI escapes.
	if strings.Contains(out, "\x1b[") {
		t.Errorf("failure report contains ANSI escapes:\n%q", out)
	}
}

func TestPrintFailuresEmptyIsSilent(t *testing.T) {
	var buf bytes.Buffer
	printFailures(&buf, nil, []string{"iOS"})
	if buf.Len() != 0 {
		t.Errorf("printFailures wrote output for zero failures:\n%q", buf.String())
	}
}

func TestThrobberSilentOnNonTerminal(t *testing.T) {
	// A bytes.Buffer is not a *os.File, so the throbber must draw nothing.
	var buf bytes.Buffer
	th := newThrobber(&buf, "Fetching icons...")
	th.step(100)
	th.step(200)
	th.stop()
	if buf.Len() != 0 {
		t.Errorf("throbber wrote to a non-terminal, want silent:\n%q", buf.String())
	}
}

func TestPrintPlatformsSortedAndAligned(t *testing.T) {
	var buf bytes.Buffer
	printPlatforms(&buf, []Platform{
		{APICode: "win10", Title: "Windows 10", TotalIcons: 42},
		{APICode: "ios", Title: "iOS", TotalIcons: 7},
	})
	out := buf.String()

	for _, want := range []string{"CODE", "TITLE", "ICONS", "win10", "ios", "iOS", "Windows 10", "42", "7"} {
		if !strings.Contains(out, want) {
			t.Errorf("table missing %q\n---\n%s", want, out)
		}
	}
	// Sorted by title (case-insensitive): "iOS" precedes "Windows 10".
	if strings.Index(out, "iOS") > strings.Index(out, "Windows 10") {
		t.Errorf("rows not title-sorted:\n%s", out)
	}
	// No ANSI escape codes in the plain-text output.
	if strings.Contains(out, "\x1b[") {
		t.Errorf("plain table contains ANSI escapes:\n%q", out)
	}
}
