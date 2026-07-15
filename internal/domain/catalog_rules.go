package domain

import "slices"

const (
	// PageSize is the number of icons requested per icon-list page. It is
	// load-bearing: a page shorter than PageSize signals the end of the listing.
	PageSize = 100
	// StylePackPageSize is the number of style packs requested per page.
	StylePackPageSize = 50
)

// SizeChoices are the accepted icon --size values (the default is the last).
var SizeChoices = []string{"24", "48", "96", "192", "384", "512"}

// ValidSize reports whether size is one of the accepted icon sizes.
func ValidSize(size string) bool {
	return slices.Contains(SizeChoices, size)
}

// IsShortPage reports whether an icon page holding n icons is the final page.
// The Icons8 listing terminates on the first page that returns fewer than
// PageSize icons.
func IsShortPage(n int) bool {
	return n < PageSize
}
