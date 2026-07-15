package application

import (
	"context"
	"strings"

	"github.com/alexander-danilenko/icons8-dl/internal/domain"
)

// List returns every style pack from the catalog.
func List(ctx context.Context, cat Catalog, onPage func(count int)) ([]domain.IconStylePack, error) {
	return cat.IconStylePacks(ctx, onPage)
}

// Search returns the style packs whose code or title contains query
// (case-insensitive).
func Search(ctx context.Context, cat Catalog, query string, onPage func(count int)) ([]domain.IconStylePack, error) {
	packs, err := cat.IconStylePacks(ctx, onPage)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(query)
	var matched []domain.IconStylePack
	for _, p := range packs {
		if strings.Contains(strings.ToLower(p.APICode), q) ||
			strings.Contains(strings.ToLower(p.Title), q) {
			matched = append(matched, p)
		}
	}
	return matched, nil
}

// UnknownPacks returns the requested pack codes that do not match any style
// pack's APICode (exact, case-sensitive), preserving input order.
func UnknownPacks(requested []string, packs []domain.IconStylePack) []string {
	valid := make(map[string]bool, len(packs))
	for _, p := range packs {
		valid[p.APICode] = true
	}
	var unknown []string
	for _, s := range requested {
		if !valid[s] {
			unknown = append(unknown, s)
		}
	}
	return unknown
}

// PackTitles maps each style pack's APICode to its human title, used for
// directory naming.
func PackTitles(packs []domain.IconStylePack) map[string]string {
	titles := make(map[string]string, len(packs))
	for _, p := range packs {
		titles[p.APICode] = p.Title
	}
	return titles
}
