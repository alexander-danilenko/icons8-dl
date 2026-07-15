package render

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/alexander-danilenko/icons8-dl/internal/domain"
)

// Failure is one failed download, carried to the grouped failure report. It is a
// render-facing value so this package depends only on the domain layer.
type Failure struct {
	Pack string
	Icon domain.Icon
}

// PrintIconStylePacks renders style packs as an aligned CODE / TITLE / ICONS
// table, sorted by title, in plain text to w.
func PrintIconStylePacks(w io.Writer, packs []domain.IconStylePack) {
	sorted := make([]domain.IconStylePack, len(packs))
	copy(sorted, packs)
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

// PrintFailures renders download failures grouped by style pack as plain ASCII:
//
//	Failed downloads (2):
//	  iOS:
//	    home (id-123)
//	    settings (id-456)
//
// packOrder fixes the group order (the requested-pack order). Within a group,
// icons are sorted by name then id: DownloadQueue returns failures in
// goroutine-completion order, so sorting is what makes the report deterministic.
// Nothing is printed when there are no failures, so a clean run leaves only the
// summary line.
func PrintFailures(w io.Writer, failures []Failure, packOrder []string) {
	if len(failures) == 0 {
		return
	}
	byPack := make(map[string][]Failure, len(packOrder))
	for _, f := range failures {
		byPack[f.Pack] = append(byPack[f.Pack], f)
	}
	fmt.Fprintf(w, "\nFailed downloads (%d):\n", len(failures))
	seen := make(map[string]bool, len(packOrder))
	for _, pack := range packOrder {
		if seen[pack] {
			continue
		}
		seen[pack] = true
		items := byPack[pack]
		if len(items) == 0 {
			continue
		}
		sort.SliceStable(items, func(i, j int) bool {
			if items[i].Icon.Name != items[j].Icon.Name {
				return items[i].Icon.Name < items[j].Icon.Name
			}
			return items[i].Icon.ID < items[j].Icon.ID
		})
		fmt.Fprintf(w, "  %s:\n", pack)
		for _, it := range items {
			fmt.Fprintf(w, "    %s (%s)\n", it.Icon.Name, it.Icon.ID)
		}
	}
}
