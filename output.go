package main

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
)

// progressBar renders download progress as a single carriage-return-updated
// line: "[####------] 40%  ✓2 ✗0 / 5", where ✓ counts successes so far, ✗ counts
// failures so far, and the trailing number is the total. It draws only when its
// destination is an interactive terminal, so a redirected or piped stream never
// receives the carriage-return escapes (nor the UTF-8 glyphs). The zero value is
// not usable; construct with newProgressBar.
type progressBar struct {
	w         io.Writer
	total     int
	width     int
	tty       bool
	mu        sync.Mutex
	current   int
	succeeded int
	failed    int
}

// newProgressBar returns a bar that draws to w for a known total.
func newProgressBar(w io.Writer, total int) *progressBar {
	return &progressBar{w: w, total: total, width: 30, tty: isTerminal(w)}
}

// add records one completed item — ok reports whether its download succeeded —
// and redraws (terminal only). It is safe to call concurrently: downloadAll
// calls it once per finished download.
func (p *progressBar) add(ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.current++
	if ok {
		p.succeeded++
	} else {
		p.failed++
	}
	if !p.tty {
		return
	}
	pct := 0.0
	if p.total > 0 {
		pct = float64(p.current) / float64(p.total)
	}
	filled := int(pct * float64(p.width))
	bar := strings.Repeat("#", filled) + strings.Repeat("-", p.width-filled)
	fmt.Fprintf(p.w, "\r[%s] %3.0f%%  ✓%d ✗%d / %d", bar, pct*100, p.succeeded, p.failed, p.total)
}

// finish ends the progress line (terminal only).
func (p *progressBar) finish() {
	if !p.tty {
		return
	}
	fmt.Fprint(p.w, "\n")
}

// throbber shows indeterminate progress for a paginating fetch as a single
// carriage-return-updated line. It has two drivers for two callers:
//
//   - step(count) — the serial platforms fetch (list/search). count is the
//     running total and the tick doubles as the page number, rendered as
//     "⠙ Fetching styles 50 (page 1)".
//   - addPage(delta) — the concurrent icon-assembly fetch, where several styles
//     paginate at once. Each caller reports a per-style delta; addPage locks,
//     accumulates a cumulative total, and drops the "(page N)" suffix (page
//     numbers are meaningless once pages interleave across styles), rendering
//     "⠙ Fetching icons 1300".
//
// Like progressBar it draws only to an interactive terminal (redirected/piped
// output gets nothing) and its glyph is the only non-ASCII it emits. The zero
// value is not usable; construct with newThrobber.
type throbber struct {
	w       io.Writer
	label   string
	tty     bool
	tick    int
	lastLen int
	mu      sync.Mutex // guards addPage's concurrent callers
	total   int        // cumulative count for addPage
}

// throbberFrames are the braille spin glyphs, advanced one per fetched page.
var throbberFrames = [...]string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// newThrobber returns a throbber that draws label + counts to w.
func newThrobber(w io.Writer, label string) *throbber {
	return &throbber{w: w, label: label, tty: isTerminal(w)}
}

// step advances the spin one frame and redraws with the running item count
// (terminal only). Call once per fetched page; the tick doubles as the page
// number. Trailing spaces overwrite any leftover from a longer previous line.
func (t *throbber) step(count int) {
	t.tick++
	if !t.tty {
		return
	}
	line := fmt.Sprintf("%s %s %d (page %d)", throbberFrames[t.tick%len(throbberFrames)], t.label, count, t.tick)
	fmt.Fprintf(t.w, "\r%s%s", line, strings.Repeat(" ", max(t.lastLen-len(line), 0)))
	t.lastLen = len(line)
}

// addPage adds delta items to the cumulative total, advances the spin one
// frame, and redraws (terminal only). Unlike step it is safe to call
// concurrently, so the parallel fetch-and-assemble phase can drive one throbber
// from many goroutines at once.
func (t *throbber) addPage(delta int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.total += delta
	t.tick++
	if !t.tty {
		return
	}
	line := fmt.Sprintf("%s %s %d", throbberFrames[t.tick%len(throbberFrames)], t.label, t.total)
	fmt.Fprintf(t.w, "\r%s%s", line, strings.Repeat(" ", max(t.lastLen-len(line), 0)))
	t.lastLen = len(line)
}

// stop erases the throbber line so following output starts clean (terminal
// only, and only if anything was drawn).
func (t *throbber) stop() {
	if !t.tty || t.lastLen == 0 {
		return
	}
	fmt.Fprintf(t.w, "\r%s\r", strings.Repeat(" ", t.lastLen))
	t.lastLen = 0
}

// isTerminal reports whether w is an interactive character device.
func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// printPlatforms renders platforms as an aligned CODE / TITLE / ICONS table,
// sorted by title, in plain text to w.
func printPlatforms(w io.Writer, platforms []Platform) {
	sorted := make([]Platform, len(platforms))
	copy(sorted, platforms)
	sort.SliceStable(sorted, func(i, j int) bool {
		return strings.ToLower(sorted[i].Title) < strings.ToLower(sorted[j].Title)
	})

	codeW, titleW := len("CODE"), len("TITLE")
	for _, p := range sorted {
		if len(p.APICode) > codeW {
			codeW = len(p.APICode)
		}
		if len(p.Title) > titleW {
			titleW = len(p.Title)
		}
	}

	fmt.Fprintf(w, "%-*s  %-*s  %s\n", codeW, "CODE", titleW, "TITLE", "ICONS")
	for _, p := range sorted {
		fmt.Fprintf(w, "%-*s  %-*s  %d\n", codeW, p.APICode, titleW, p.Title, p.TotalIcons)
	}
}

// printFailures renders download failures grouped by style as plain ASCII:
//
//	Failed downloads (2):
//	  iOS:
//	    home (id-123)
//	    settings (id-456)
//
// styleOrder fixes the group order (the requested-style order). Within a group,
// icons are sorted by name then id: downloadAll returns failures in
// goroutine-completion order, so sorting is what makes the report deterministic.
// Nothing is printed when there are no failures, so a clean run leaves only the
// summary line.
func printFailures(w io.Writer, failures []queued, styleOrder []string) {
	if len(failures) == 0 {
		return
	}
	byStyle := make(map[string][]queued, len(styleOrder))
	for _, f := range failures {
		byStyle[f.style] = append(byStyle[f.style], f)
	}
	fmt.Fprintf(w, "\nFailed downloads (%d):\n", len(failures))
	seen := make(map[string]bool, len(styleOrder))
	for _, style := range styleOrder {
		if seen[style] {
			continue
		}
		seen[style] = true
		items := byStyle[style]
		if len(items) == 0 {
			continue
		}
		sort.SliceStable(items, func(i, j int) bool {
			if items[i].icon.Name != items[j].icon.Name {
				return items[i].icon.Name < items[j].icon.Name
			}
			return items[i].icon.ID < items[j].icon.ID
		})
		fmt.Fprintf(w, "  %s:\n", style)
		for _, it := range items {
			fmt.Fprintf(w, "    %s (%s)\n", it.icon.Name, it.icon.ID)
		}
	}
}
