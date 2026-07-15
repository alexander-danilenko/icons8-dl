package render

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
)

// ProgressBar renders download progress as a single carriage-return-updated
// line: "[####------] 40%  ✓2 ✗0 / 5", where ✓ counts successes so far, ✗ counts
// failures so far, and the trailing number is the total. It draws only when its
// destination is an interactive terminal, so a redirected or piped stream never
// receives the carriage-return escapes (nor the UTF-8 glyphs). The zero value is
// not usable; construct with NewProgressBar.
type ProgressBar struct {
	w         io.Writer
	total     int
	width     int
	tty       bool
	mu        sync.Mutex
	current   int
	succeeded int
	failed    int
}

// NewProgressBar returns a bar that draws to w for a known total.
func NewProgressBar(w io.Writer, total int) *ProgressBar {
	return &ProgressBar{w: w, total: total, width: 30, tty: isTerminal(w)}
}

// Add records one completed item — ok reports whether its download succeeded —
// and redraws (terminal only). It is safe to call concurrently: DownloadQueue
// calls it once per finished download.
func (p *ProgressBar) Add(ok bool) {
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

// Finish ends the progress line (terminal only).
func (p *ProgressBar) Finish() {
	if !p.tty {
		return
	}
	fmt.Fprint(p.w, "\n")
}

// Throbber shows indeterminate progress for a paginating fetch as a single
// carriage-return-updated line. It has two drivers for two callers:
//
//   - Step(count) — the serial style-packs fetch (list/search). count is the
//     running total and the tick doubles as the page number, rendered as
//     "⠙ Fetching styles 50 (page 1)".
//   - AddPage(delta) — the concurrent icon-assembly fetch, where several packs
//     paginate at once. Each caller reports a per-pack delta; AddPage locks,
//     accumulates a cumulative total, and drops the "(page N)" suffix (page
//     numbers are meaningless once pages interleave across packs), rendering
//     "⠙ Fetching icons 1300".
//
// Like ProgressBar it draws only to an interactive terminal (redirected/piped
// output gets nothing) and its glyph is the only non-ASCII it emits. The zero
// value is not usable; construct with NewThrobber.
type Throbber struct {
	w       io.Writer
	label   string
	tty     bool
	tick    int
	lastLen int
	mu      sync.Mutex // guards AddPage's concurrent callers
	total   int        // cumulative count for AddPage
}

// throbberFrames are the braille spin glyphs, advanced one per fetched page.
var throbberFrames = [...]string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// NewThrobber returns a throbber that draws label + counts to w.
func NewThrobber(w io.Writer, label string) *Throbber {
	return &Throbber{w: w, label: label, tty: isTerminal(w)}
}

// Step advances the spin one frame and redraws with the running item count
// (terminal only). Call once per fetched page; the tick doubles as the page
// number. Trailing spaces overwrite any leftover from a longer previous line.
func (t *Throbber) Step(count int) {
	t.tick++
	if !t.tty {
		return
	}
	line := fmt.Sprintf("%s %s %d (page %d)", throbberFrames[t.tick%len(throbberFrames)], t.label, count, t.tick)
	fmt.Fprintf(t.w, "\r%s%s", line, strings.Repeat(" ", max(t.lastLen-len(line), 0)))
	t.lastLen = len(line)
}

// AddPage adds delta items to the cumulative total, advances the spin one frame,
// and redraws (terminal only). Unlike Step it is safe to call concurrently, so
// the parallel fetch-and-assemble phase can drive one throbber from many
// goroutines at once.
func (t *Throbber) AddPage(delta int) {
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

// Stop erases the throbber line so following output starts clean (terminal only,
// and only if anything was drawn).
func (t *Throbber) Stop() {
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
