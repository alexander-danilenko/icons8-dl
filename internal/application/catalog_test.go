package application

import (
	"context"
	"errors"
	"testing"

	"github.com/alexander-danilenko/icons8-dl/internal/domain"
)

func samplePacks() []domain.IconStylePack {
	return []domain.IconStylePack{
		{APICode: "ios", Title: "iOS", TotalIcons: 100},
		{APICode: "win10", Title: "Windows 10", TotalIcons: 200},
		{APICode: "material", Title: "Material", TotalIcons: 300},
	}
}

func TestListReturnsEveryPack(t *testing.T) {
	cat := &fakeCatalog{packs: samplePacks()}
	got, err := List(context.Background(), cat, nil)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got) != 3 {
		t.Errorf("List returned %d packs, want 3", len(got))
	}
}

func TestSearchMatchesCodeAndTitle(t *testing.T) {
	cat := &fakeCatalog{packs: samplePacks()}
	tests := []struct {
		query string
		want  int
	}{
		{"ios", 1},     // code
		{"WINDOWS", 1}, // title, case-insensitive
		{"ma", 1},      // partial title "Material"
		{"nomatch", 0}, // none
	}
	for _, tt := range tests {
		got, err := Search(context.Background(), cat, tt.query, nil)
		if err != nil {
			t.Fatalf("Search(%q): %v", tt.query, err)
		}
		if len(got) != tt.want {
			t.Errorf("Search(%q) = %d matches, want %d", tt.query, len(got), tt.want)
		}
	}
}

func TestListAndSearchPropagateError(t *testing.T) {
	cat := &fakeCatalog{packsErr: errors.New("fetch failed")}
	if _, err := List(context.Background(), cat, nil); err == nil {
		t.Error("List = nil error, want propagated fetch error")
	}
	if _, err := Search(context.Background(), cat, "ios", nil); err == nil {
		t.Error("Search = nil error, want propagated fetch error")
	}
}

func TestUnknownPacks(t *testing.T) {
	packs := samplePacks()
	got := UnknownPacks([]string{"ios", "nope", "material", "bad"}, packs)
	if len(got) != 2 || got[0] != "nope" || got[1] != "bad" {
		t.Errorf("UnknownPacks = %v, want [nope bad] in order", got)
	}
	if u := UnknownPacks([]string{"ios", "win10"}, packs); len(u) != 0 {
		t.Errorf("UnknownPacks(all known) = %v, want empty", u)
	}
}

func TestPackTitles(t *testing.T) {
	titles := PackTitles(samplePacks())
	if titles["ios"] != "iOS" || titles["material"] != "Material" {
		t.Errorf("PackTitles = %v, want ios->iOS, material->Material", titles)
	}
}
