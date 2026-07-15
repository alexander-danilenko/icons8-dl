package render

import (
	"bytes"
	"strings"
	"testing"

	"github.com/alexander-danilenko/icons8-dl/internal/domain"
)

func TestPrintFailuresGroupedByPack(t *testing.T) {
	var buf bytes.Buffer
	// Passed in completion order (search before home) to prove the report sorts
	// within a group rather than echoing arrival order.
	failures := []Failure{
		{Pack: "iOS", Icon: domain.Icon{ID: "id-3", Name: "search"}},
		{Pack: "Windows 10", Icon: domain.Icon{ID: "id-2", Name: "settings"}},
		{Pack: "iOS", Icon: domain.Icon{ID: "id-1", Name: "home"}},
	}
	PrintFailures(&buf, failures, []string{"iOS", "Windows 10"})
	out := buf.String()

	for _, want := range []string{"Failed downloads (3):", "iOS:", "home (id-1)", "search (id-3)", "Windows 10:", "settings (id-2)"} {
		if !strings.Contains(out, want) {
			t.Errorf("report missing %q\n---\n%s", want, out)
		}
	}
	if strings.Index(out, "iOS:") > strings.Index(out, "Windows 10:") {
		t.Errorf("groups not in requested order:\n%s", out)
	}
	if strings.Index(out, "home (id-1)") > strings.Index(out, "search (id-3)") {
		t.Errorf("within-group icons not name-sorted:\n%s", out)
	}
	if strings.Contains(out, "\x1b[") {
		t.Errorf("failure report contains ANSI escapes:\n%q", out)
	}
}

func TestPrintFailuresEmptyIsSilent(t *testing.T) {
	var buf bytes.Buffer
	PrintFailures(&buf, nil, []string{"iOS"})
	if buf.Len() != 0 {
		t.Errorf("PrintFailures wrote output for zero failures:\n%q", buf.String())
	}
}

func TestPrintIconStylePacksSortedAndAligned(t *testing.T) {
	var buf bytes.Buffer
	PrintIconStylePacks(&buf, []domain.IconStylePack{
		{APICode: "win10", Title: "Windows 10", TotalIcons: 42},
		{APICode: "ios", Title: "iOS", TotalIcons: 7},
	})
	out := buf.String()

	for _, want := range []string{"CODE", "TITLE", "ICONS", "win10", "ios", "iOS", "Windows 10", "42", "7"} {
		if !strings.Contains(out, want) {
			t.Errorf("table missing %q\n---\n%s", want, out)
		}
	}
	if strings.Index(out, "iOS") > strings.Index(out, "Windows 10") {
		t.Errorf("rows not title-sorted:\n%s", out)
	}
	if strings.Contains(out, "\x1b[") {
		t.Errorf("plain table contains ANSI escapes:\n%q", out)
	}
}
