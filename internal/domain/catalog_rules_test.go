package domain

import (
	"encoding/json"
	"testing"
)

func TestValidSize(t *testing.T) {
	for _, s := range []string{"24", "48", "96", "192", "384", "512"} {
		if !ValidSize(s) {
			t.Errorf("ValidSize(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"", "0", "100", "-1", "1024"} {
		if ValidSize(s) {
			t.Errorf("ValidSize(%q) = true, want false", s)
		}
	}
}

func TestIsShortPage(t *testing.T) {
	if IsShortPage(PageSize) {
		t.Errorf("IsShortPage(%d) = true, want false (a full page is not short)", PageSize)
	}
	if !IsShortPage(0) {
		t.Error("IsShortPage(0) = false, want true")
	}
	if !IsShortPage(PageSize - 1) {
		t.Errorf("IsShortPage(%d) = false, want true", PageSize-1)
	}
}

// TestIconStylePackJSONDecode guards the rename: the JSON tags are unchanged
// from the wire ("platform") shape, so a captured Icons8 style-packs payload
// still decodes into IconStylePack exactly as it did into the old Platform type.
func TestIconStylePackJSONDecode(t *testing.T) {
	const payload = `{"success":true,"pages":3,"docs":[{"apiCode":"ios","title":"iOS","totalIcons":1200}]}`
	var resp IconStylePackResponse
	if err := json.Unmarshal([]byte(payload), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !resp.Success || resp.Pages != 3 || len(resp.Docs) != 1 {
		t.Fatalf("decoded envelope = %+v, want success/pages=3/1 doc", resp)
	}
	got := resp.Docs[0]
	if got.APICode != "ios" || got.Title != "iOS" || got.TotalIcons != 1200 {
		t.Errorf("decoded pack = %+v, want {ios iOS 1200}", got)
	}
}
