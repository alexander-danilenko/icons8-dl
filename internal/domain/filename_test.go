package domain

import "testing"

func TestSanitizeFilename(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"clean", "home", "home"},
		{"slash", "a/b", "a_b"},
		{"backslash", `a\b`, "a_b"},
		{"colon", "a:b", "a_b"},
		{"quote", `a"b`, "a_b"},
		{"angles", "a<b>c", "a_b_c"},
		{"pipe", "a|b", "a_b"},
		{"question", "a?b", "a_b"},
		{"star", "a*b", "a_b"},
		{"multiple", `a<b>:"/\|?*c`, "a_b________c"},
		{"unicode kept", "café", "café"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SanitizeFilename(tt.in); got != tt.want {
				t.Errorf("SanitizeFilename(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestSafeStyleDir(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"plain", "iOS", "iOS"},
		{"empty", "", "_"},
		{"dot", ".", "_"},
		{"dotdot", "..", "_"},
		{"traversal chars sanitized", "../etc", ".._etc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SafeStyleDir(tt.in); got != tt.want {
				t.Errorf("SafeStyleDir(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestResolveNamesUnique(t *testing.T) {
	got := ResolveNames([]Icon{{ID: "1", Name: "home"}, {ID: "2", Name: "settings"}})
	if got["1"] != "home.png" {
		t.Errorf("id 1 = %q, want home.png", got["1"])
	}
	if got["2"] != "settings.png" {
		t.Errorf("id 2 = %q, want settings.png", got["2"])
	}
}

func TestResolveNamesDuplicateBatch(t *testing.T) {
	got := ResolveNames([]Icon{
		{ID: "1", Name: "home"},
		{ID: "2", Name: "home"},
		{ID: "3", Name: "home"},
	})
	want := map[string]string{"1": "home.png", "2": "home(1).png", "3": "home(2).png"}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("id %s = %q, want %q", id, got[id], w)
		}
	}
}

func TestResolveNamesDuplicateBatchCaseInsensitive(t *testing.T) {
	// Within-batch duplicates collide case-insensitively: "HOME" reuses the
	// "home.png" slot and gets a suffix, keeping resolution stable across runs.
	got := ResolveNames([]Icon{{ID: "1", Name: "home"}, {ID: "2", Name: "HOME"}})
	if got["1"] != "home.png" || got["2"] != "HOME(1).png" {
		t.Errorf("names = %v, want home.png / HOME(1).png", got)
	}
}

func TestResolveNamesEmptyInput(t *testing.T) {
	if got := ResolveNames(nil); len(got) != 0 {
		t.Errorf("ResolveNames(nil) = %v, want empty", got)
	}
}
