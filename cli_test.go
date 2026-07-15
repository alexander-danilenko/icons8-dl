package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

// runCLI invokes run with buffers and returns exit code, stdout, stderr.
func runCLI(t *testing.T, args []string, ep endpoints) (int, string, string) {
	t.Helper()
	var out, errBuf strings.Builder
	code := run(context.Background(), args, "1.0.0", &out, &errBuf, ep)
	return code, out.String(), errBuf.String()
}

// iconAPIServer returns a server serving one short page of n icons.
func iconAPIServer(t *testing.T, n int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		off, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		var icons []Icon
		if off == 0 {
			icons = make([]Icon, n)
			for i := range n {
				icons[i] = Icon{ID: fmt.Sprintf("id-%d", i), Name: fmt.Sprintf("icon-%d", i)}
			}
		}
		_ = json.NewEncoder(w).Encode(IconResponse{Success: true, Icons: icons})
	}))
}

func imageServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("PNGDATA"))
	}))
}

// platformsServer serves a single page mapping the given code→title pairs.
func platformsServer(t *testing.T, pairs map[string]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		docs := make([]Platform, 0, len(pairs))
		for code, title := range pairs {
			docs = append(docs, Platform{APICode: code, Title: title, TotalIcons: 1})
		}
		_ = json.NewEncoder(w).Encode(PlatformResponse{Success: true, Pages: 1, Docs: docs})
	}))
}

// countingPlatformsServer serves the given pairs and counts every request, so a
// test can assert whether the on-disk cache was consulted between runs.
func countingPlatformsServer(t *testing.T, pairs map[string]string, hits *int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(hits, 1)
		docs := make([]Platform, 0, len(pairs))
		for code, title := range pairs {
			docs = append(docs, Platform{APICode: code, Title: title, TotalIcons: 1})
		}
		_ = json.NewEncoder(w).Encode(PlatformResponse{Success: true, Pages: 1, Docs: docs})
	}))
}

func TestVersion(t *testing.T) {
	code, out, _ := runCLI(t, []string{"--version"}, endpoints{})
	if code != 0 {
		t.Errorf("exit = %d, want 0", code)
	}
	if strings.TrimSpace(out) != "icons8-dl, version 1.0.0" {
		t.Errorf("stdout = %q, want %q", out, "icons8-dl, version 1.0.0\n")
	}
}

func TestMissingStyle(t *testing.T) {
	dir := t.TempDir()
	code, out, _ := runCLI(t, []string{"-d", dir}, endpoints{})
	if code != 1 {
		t.Errorf("exit = %d, want 1", code)
	}
	if !strings.Contains(out, "at least one style is required") {
		t.Errorf("output missing required-style error:\n%s", out)
	}
}

func TestInvalidSize(t *testing.T) {
	dir := t.TempDir()
	code, _, errOut := runCLI(t, []string{"ios", "-s", "999", "-d", dir}, endpoints{})
	if code != 2 {
		t.Errorf("exit = %d, want 2", code)
	}
	if !strings.Contains(errOut, "invalid value for --size") {
		t.Errorf("stderr missing size error:\n%s", errOut)
	}
}

func TestValidSizesAccepted(t *testing.T) {
	for _, size := range sizeChoices {
		if !validSize(size) {
			t.Errorf("validSize(%q) = false, want true", size)
		}
	}
	if validSize("100") {
		t.Error("validSize(100) = true, want false")
	}
}

func TestUnknownFlag(t *testing.T) {
	code, _, _ := runCLI(t, []string{"--bogus"}, endpoints{})
	if code != 2 {
		t.Errorf("exit = %d, want 2 for unknown flag", code)
	}
}

func TestRemovedStyleFlagIsUnknown(t *testing.T) {
	// -S/--style were removed; they must now be rejected as unknown flags.
	code, _, _ := runCLI(t, []string{"-S", "ios"}, endpoints{})
	if code != 2 {
		t.Errorf("exit = %d, want 2 for removed -S flag", code)
	}
}

func TestHelp(t *testing.T) {
	code, _, errOut := runCLI(t, []string{"--help"}, endpoints{})
	if code != 0 {
		t.Errorf("exit = %d, want 0", code)
	}
	if !strings.Contains(errOut, "Usage:") {
		t.Errorf("help output missing usage:\n%s", errOut)
	}
}

func TestOrchestrationHappyPath(t *testing.T) {
	apiSrv := iconAPIServer(t, 5)
	defer apiSrv.Close()
	imgSrv := imageServer(t)
	defer imgSrv.Close()
	platSrv := platformsServer(t, map[string]string{"ios": "iOS"})
	defer platSrv.Close()

	dir := t.TempDir()
	ep := endpoints{apiBaseURL: apiSrv.URL, dlBaseURL: imgSrv.URL, platformsBaseURL: platSrv.URL}
	// -C avoids touching the shared on-disk cache during tests.
	code, out, _ := runCLI(t, []string{"ios", "-d", dir, "-C"}, ep)

	if code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	for _, want := range []string{"Downloading to", "5 icons", "Done:", "5 downloaded"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q\n---\n%s", want, out)
		}
	}
	// All five icons written under the title-named subdirectory.
	for i := range 5 {
		p := filepath.Join(dir, "iOS", fmt.Sprintf("icon-%d.png", i))
		got, err := os.ReadFile(p)
		if err != nil {
			t.Errorf("missing file %s: %v", p, err)
			continue
		}
		if string(got) != "PNGDATA" {
			t.Errorf("file %s = %q, want PNGDATA", p, got)
		}
	}
}

func TestMultipleStylesEachGetSubdir(t *testing.T) {
	apiSrv := iconAPIServer(t, 2)
	defer apiSrv.Close()
	imgSrv := imageServer(t)
	defer imgSrv.Close()
	platSrv := platformsServer(t, map[string]string{"ios": "iOS", "win10": "Windows 10"})
	defer platSrv.Close()

	dir := t.TempDir()
	ep := endpoints{apiBaseURL: apiSrv.URL, dlBaseURL: imgSrv.URL, platformsBaseURL: platSrv.URL}
	code, out, _ := runCLI(t, []string{"ios", "win10", "-d", dir, "-C"}, ep)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}

	for _, sub := range []string{"iOS", "Windows 10"} {
		p := filepath.Join(dir, sub, "icon-0.png")
		if _, err := os.Stat(p); err != nil {
			t.Errorf("expected file %s: %v", p, err)
		}
	}
}

func TestUnknownStyleRejected(t *testing.T) {
	apiSrv := iconAPIServer(t, 1)
	defer apiSrv.Close()
	imgSrv := imageServer(t)
	defer imgSrv.Close()
	// Platforms server knows nothing about "mystery" → the run is rejected before
	// any download or directory creation.
	platSrv := platformsServer(t, map[string]string{"ios": "iOS"})
	defer platSrv.Close()

	dir := t.TempDir()
	ep := endpoints{apiBaseURL: apiSrv.URL, dlBaseURL: imgSrv.URL, platformsBaseURL: platSrv.URL}
	code, out, _ := runCLI(t, []string{"mystery", "-d", dir, "-C"}, ep)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 for unknown style", code)
	}
	if !strings.Contains(out, "unknown style(s): mystery") {
		t.Errorf("output missing unknown-style error:\n%s", out)
	}
	if !strings.Contains(out, "icons8-dl list") {
		t.Errorf("output should suggest the list command:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "mystery")); !os.IsNotExist(err) {
		t.Errorf("no directory should be created for a rejected style, got err=%v", err)
	}
}

func TestMixedKnownUnknownAbortsRun(t *testing.T) {
	apiSrv := iconAPIServer(t, 1)
	defer apiSrv.Close()
	imgSrv := imageServer(t)
	defer imgSrv.Close()
	platSrv := platformsServer(t, map[string]string{"ios": "iOS"})
	defer platSrv.Close()

	dir := t.TempDir()
	ep := endpoints{apiBaseURL: apiSrv.URL, dlBaseURL: imgSrv.URL, platformsBaseURL: platSrv.URL}
	// "ios" is valid but "bogus" is not: a single unknown style aborts the whole
	// run before anything is downloaded.
	code, out, _ := runCLI(t, []string{"ios", "bogus", "-d", dir, "-C"}, ep)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 when any style is unknown", code)
	}
	if !strings.Contains(out, "unknown style(s): bogus") {
		t.Errorf("output missing unknown-style error:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "iOS")); !os.IsNotExist(err) {
		t.Errorf("valid style must not download when another style is unknown, got err=%v", err)
	}
}

func TestPlatformsFetchFailureFailsEarly(t *testing.T) {
	apiSrv := iconAPIServer(t, 1)
	defer apiSrv.Close()
	imgSrv := imageServer(t)
	defer imgSrv.Close()
	// Platforms endpoint returns 500 → styles cannot be validated, so the run
	// fails early rather than downloading an unverified style.
	platSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer platSrv.Close()

	dir := t.TempDir()
	ep := endpoints{apiBaseURL: apiSrv.URL, dlBaseURL: imgSrv.URL, platformsBaseURL: platSrv.URL}
	code, out, _ := runCLI(t, []string{"ios", "-d", dir, "-C"}, ep)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 when the style list cannot be fetched", code)
	}
	if !strings.Contains(out, "could not fetch the style list") {
		t.Errorf("output missing validation-fetch error:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "ios")); !os.IsNotExist(err) {
		t.Errorf("no download should occur when validation fails, got err=%v", err)
	}
}

func TestInterleavedFlagsAndStyles(t *testing.T) {
	apiSrv := iconAPIServer(t, 1)
	defer apiSrv.Close()
	imgSrv := imageServer(t)
	defer imgSrv.Close()
	platSrv := platformsServer(t, map[string]string{"ios": "iOS", "win10": "Windows 10"})
	defer platSrv.Close()

	dir := t.TempDir()
	ep := endpoints{apiBaseURL: apiSrv.URL, dlBaseURL: imgSrv.URL, platformsBaseURL: platSrv.URL}
	// Flags before, between, and after positional styles.
	code, out, errOut := runCLI(t, []string{"ios", "-s", "96", "win10", "-d", dir, "-C"}, ep)
	if code != 0 {
		t.Fatalf("exit = %d (%s)", code, errOut)
	}
	for _, sub := range []string{"iOS", "Windows 10"} {
		if _, err := os.Stat(filepath.Join(dir, sub, "icon-0.png")); err != nil {
			t.Errorf("expected %s subdir: %v\n%s", sub, err, out)
		}
	}
}

func TestNoIconsExitsZero(t *testing.T) {
	apiSrv := iconAPIServer(t, 0)
	defer apiSrv.Close()
	platSrv := platformsServer(t, map[string]string{"ios": "iOS"})
	defer platSrv.Close()
	ep := endpoints{apiBaseURL: apiSrv.URL, dlBaseURL: "http://unused.invalid", platformsBaseURL: platSrv.URL}

	dir := t.TempDir()
	code, out, _ := runCLI(t, []string{"ios", "-d", dir, "-C"}, ep)
	if code != 0 {
		t.Errorf("exit = %d, want 0", code)
	}
	if !strings.Contains(out, "No icons found") {
		t.Errorf("output missing no-icons message:\n%s", out)
	}
}

func TestFetchFailureSingleStyleExitsOne(t *testing.T) {
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer apiSrv.Close()
	platSrv := platformsServer(t, map[string]string{"ios": "iOS"})
	defer platSrv.Close()
	ep := endpoints{apiBaseURL: apiSrv.URL, dlBaseURL: "http://unused.invalid", platformsBaseURL: platSrv.URL}

	dir := t.TempDir()
	code, out, _ := runCLI(t, []string{"ios", "-d", dir, "-C"}, ep)
	if code != 1 {
		t.Errorf("exit = %d, want 1 (only style failed)", code)
	}
	if !strings.Contains(out, "could not fetch icons") {
		t.Errorf("output missing fetch-failure message:\n%s", out)
	}
}

func TestInterruptAbortsQuietly(t *testing.T) {
	apiSrv := iconAPIServer(t, 5)
	defer apiSrv.Close()
	imgSrv := imageServer(t)
	defer imgSrv.Close()
	platSrv := platformsServer(t, map[string]string{"ios": "iOS"})
	defer platSrv.Close()

	dir := t.TempDir()
	ep := endpoints{apiBaseURL: apiSrv.URL, dlBaseURL: imgSrv.URL, platformsBaseURL: platSrv.URL}

	// A cancelled context simulates Ctrl+C: the first API request fails with
	// context.Canceled, which must be reported as a clean abort, not an error.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var out, errBuf strings.Builder
	code := run(ctx, []string{"ios", "-d", dir, "-C"}, "1.0.0", &out, &errBuf, ep)

	if code != exitInterrupted {
		t.Errorf("exit = %d, want %d (SIGINT)", code, exitInterrupted)
	}
	if !strings.Contains(out.String(), "Aborted") {
		t.Errorf("output missing abort message:\n%s", out.String())
	}
	// The interrupt must not surface as an error or a failed-download list.
	for _, unwanted := range []string{"Error:", "context canceled", "Failed downloads"} {
		if strings.Contains(out.String(), unwanted) {
			t.Errorf("aborted run leaked %q:\n%s", unwanted, out.String())
		}
	}
}

func TestStyleCodePathStaysInsideTarget(t *testing.T) {
	// A user-supplied ".." style code must not escape the target directory.
	apiSrv := iconAPIServer(t, 1)
	defer apiSrv.Close()
	imgSrv := imageServer(t)
	defer imgSrv.Close()
	// ".." is a "known" style here so it passes validation and still exercises
	// safeStyleDir's path-safety sanitization (defense in depth).
	platSrv := platformsServer(t, map[string]string{"..": ".."})
	defer platSrv.Close()

	base := t.TempDir()
	dir := filepath.Join(base, "target")
	ep := endpoints{apiBaseURL: apiSrv.URL, dlBaseURL: imgSrv.URL, platformsBaseURL: platSrv.URL}
	code, _, _ := runCLI(t, []string{"..", "-d", dir, "-C"}, ep)
	if code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	// The icon must land under the sanitized "_" dir inside the target, never in
	// the parent of the target.
	if _, err := os.Stat(filepath.Join(dir, "_", "icon-0.png")); err != nil {
		t.Errorf("expected file under target/_/: %v", err)
	}
	if _, err := os.Stat(filepath.Join(base, "icon-0.png")); err == nil {
		t.Error("icon escaped the target directory into its parent")
	}
}

// styleAwareIconServer serves icons for allowed styles and 500s for others.
func styleAwareIconServer(t *testing.T, allowed map[string]bool) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed[r.URL.Query().Get("style")] {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		icons := []Icon{{ID: "id-0", Name: "icon-0"}}
		_ = json.NewEncoder(w).Encode(IconResponse{Success: true, Icons: icons})
	}))
}

// TestFetchFailureAbortsMultiStyleRun replaces the old partial-success test:
// assembly is all-or-nothing, so a single style's fetch failure aborts the whole
// run before anything is downloaded — the good style's files must never appear.
func TestFetchFailureAbortsMultiStyleRun(t *testing.T) {
	apiSrv := styleAwareIconServer(t, map[string]bool{"good": true}) // "bad" 500s
	defer apiSrv.Close()
	imgSrv := imageServer(t)
	defer imgSrv.Close()
	platSrv := platformsServer(t, map[string]string{"good": "Good", "bad": "Bad"})
	defer platSrv.Close()

	dir := t.TempDir()
	ep := endpoints{apiBaseURL: apiSrv.URL, dlBaseURL: imgSrv.URL, platformsBaseURL: platSrv.URL}
	code, out, _ := runCLI(t, []string{"bad", "good", "-d", dir, "-C"}, ep)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (any fetch failure aborts)\n%s", code, out)
	}
	if !strings.Contains(out, "could not fetch icons") {
		t.Errorf("output missing fetch-failure message:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "Good", "icon-0.png")); !os.IsNotExist(err) {
		t.Errorf("no style may download when another style's fetch fails, got err=%v", err)
	}
}

// TestMultiStyleFetchFailureExitsOne: when every style's list 500s, the first
// failure aborts and the run exits 1 (abort-on-first-error, not all-must-fail).
func TestMultiStyleFetchFailureExitsOne(t *testing.T) {
	apiSrv := styleAwareIconServer(t, map[string]bool{}) // everything 500s
	defer apiSrv.Close()
	platSrv := platformsServer(t, map[string]string{"a": "A", "b": "B"})
	defer platSrv.Close()

	dir := t.TempDir()
	ep := endpoints{apiBaseURL: apiSrv.URL, dlBaseURL: "http://unused.invalid", platformsBaseURL: platSrv.URL}
	code, _, _ := runCLI(t, []string{"a", "b", "-d", dir, "-C"}, ep)
	if code != 1 {
		t.Errorf("exit = %d, want 1 (fetch failure aborts)", code)
	}
}

// TestMultiStyleDownloadFailuresListed: both styles fetch fine, but some icon
// downloads fail. The run still exits 0 and lists the failed icons grouped by
// style.
func TestMultiStyleDownloadFailuresListed(t *testing.T) {
	apiSrv := iconAPIServer(t, 2)
	defer apiSrv.Close()
	// Image server fails only for icon-0, succeeds for icon-1, per style.
	imgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.RawQuery, "id-0") {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte("PNGDATA"))
	}))
	defer imgSrv.Close()
	platSrv := platformsServer(t, map[string]string{"ios": "iOS", "win10": "Windows 10"})
	defer platSrv.Close()

	dir := t.TempDir()
	ep := endpoints{apiBaseURL: apiSrv.URL, dlBaseURL: imgSrv.URL, platformsBaseURL: platSrv.URL}
	code, out, _ := runCLI(t, []string{"ios", "win10", "-d", dir, "-C"}, ep)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (download failures are not fatal)\n%s", code, out)
	}
	// One icon per style failed (id-0), so the report lists both, grouped.
	if !strings.Contains(out, "Failed downloads (2):") {
		t.Errorf("output missing grouped failure header:\n%s", out)
	}
	for _, want := range []string{"iOS:", "Windows 10:", "icon-0 (id-0)"} {
		if !strings.Contains(out, want) {
			t.Errorf("failure report missing %q\n---\n%s", want, out)
		}
	}
	// The succeeding icon (id-1) was still written under each style.
	for _, sub := range []string{"iOS", "Windows 10"} {
		if _, err := os.Stat(filepath.Join(dir, sub, "icon-1.png")); err != nil {
			t.Errorf("expected %s/icon-1.png: %v", sub, err)
		}
	}
}

func TestVerboseLogsToStderr(t *testing.T) {
	apiSrv := iconAPIServer(t, 3)
	defer apiSrv.Close()
	imgSrv := imageServer(t)
	defer imgSrv.Close()
	platSrv := platformsServer(t, map[string]string{"ios": "iOS"})
	defer platSrv.Close()

	dir := t.TempDir()
	ep := endpoints{apiBaseURL: apiSrv.URL, dlBaseURL: imgSrv.URL, platformsBaseURL: platSrv.URL}
	code, _, errOut := runCLI(t, []string{"ios", "-d", dir, "-C", "--verbose"}, ep)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, errOut)
	}
	for _, want := range []string{`"component":"cli"`, `"component":"api"`, `"component":"download"`, "Downloaded:"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr missing %q\n---\n%s", want, errOut)
		}
	}
	// Every verbose line is a standalone JSON object.
	for line := range strings.SplitSeq(strings.TrimSpace(errOut), "\n") {
		if !json.Valid([]byte(line)) {
			t.Errorf("verbose line is not valid JSON: %q", line)
		}
	}
}

func TestNonVerboseIsSilentOnStderr(t *testing.T) {
	apiSrv := iconAPIServer(t, 3)
	defer apiSrv.Close()
	imgSrv := imageServer(t)
	defer imgSrv.Close()
	platSrv := platformsServer(t, map[string]string{"ios": "iOS"})
	defer platSrv.Close()

	dir := t.TempDir()
	ep := endpoints{apiBaseURL: apiSrv.URL, dlBaseURL: imgSrv.URL, platformsBaseURL: platSrv.URL}
	code, _, errOut := runCLI(t, []string{"ios", "-d", dir, "-C"}, ep)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, errOut)
	}
	if strings.Contains(errOut, `"component"`) {
		t.Errorf("stderr should carry no logs without --verbose:\n%s", errOut)
	}
	// No session log file is left in the target directory.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".log") {
			t.Errorf("unexpected log file left behind: %s", e.Name())
		}
	}
}

func TestListVerboseLogsToStderr(t *testing.T) {
	platSrv := platformsServer(t, map[string]string{"ios": "iOS"})
	defer platSrv.Close()
	ep := endpoints{platformsBaseURL: platSrv.URL}

	code, out, errOut := runCLI(t, []string{"list", "--verbose"}, ep)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, errOut)
	}
	if !strings.Contains(out, "iOS") {
		t.Errorf("stdout missing the listed style:\n%s", out)
	}
	if !strings.Contains(errOut, `"component":"api"`) {
		t.Errorf("stderr missing verbose api logs:\n%s", errOut)
	}
}

func TestSearchVerboseStripsFlagFromQuery(t *testing.T) {
	platSrv := platformsServer(t, map[string]string{"ios": "iOS", "win10": "Windows 10"})
	defer platSrv.Close()
	ep := endpoints{platformsBaseURL: platSrv.URL}

	// -v must be honored and removed from the query, so "ios" still matches.
	code, out, errOut := runCLI(t, []string{"search", "-v", "ios"}, ep)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, errOut)
	}
	if !strings.Contains(out, "iOS") {
		t.Errorf("search should still match iOS with -v present:\n%s", out)
	}
	if strings.Contains(out, "Windows 10") {
		t.Errorf("query should be %q, not empty (matched everything):\n%s", "ios", out)
	}
	if !strings.Contains(errOut, `"component":"api"`) {
		t.Errorf("stderr missing verbose api logs:\n%s", errOut)
	}
}

func TestSearchWithoutQueryFails(t *testing.T) {
	platSrv := platformsServer(t, map[string]string{"ios": "iOS"})
	defer platSrv.Close()
	code, out, _ := runCLI(t, []string{"search"}, endpoints{platformsBaseURL: platSrv.URL})
	if code != 1 {
		t.Errorf("exit = %d, want 1 for empty search query", code)
	}
	if !strings.Contains(out, "search requires a query") {
		t.Errorf("output missing empty-query error:\n%s", out)
	}
}

// TestNoCacheAppliesToList asserts R9: --no-cache is honored by the list command
// (previously it was silently ignored). With caching disabled, a second run must
// hit the server again rather than serving from the on-disk cache.
func TestNoCacheAppliesToList(t *testing.T) {
	var hits int32
	platSrv := countingPlatformsServer(t, map[string]string{"ios": "iOS"}, &hits)
	defer platSrv.Close()
	ep := endpoints{platformsBaseURL: platSrv.URL}

	for i := range 2 {
		if code, _, _ := runCLI(t, []string{"list", "--no-cache"}, ep); code != 0 {
			t.Fatalf("run %d exit = %d, want 0", i, code)
		}
	}
	if hits < 2 {
		t.Errorf("server hits = %d, want >= 2 (--no-cache must bypass the cache on list)", hits)
	}
}

// TestNoCacheAppliesToSearch asserts R9 for the search command.
func TestNoCacheAppliesToSearch(t *testing.T) {
	var hits int32
	platSrv := countingPlatformsServer(t, map[string]string{"ios": "iOS"}, &hits)
	defer platSrv.Close()
	ep := endpoints{platformsBaseURL: platSrv.URL}

	for i := range 2 {
		if code, _, _ := runCLI(t, []string{"search", "ios", "--no-cache"}, ep); code != 0 {
			t.Fatalf("run %d exit = %d, want 0", i, code)
		}
	}
	if hits < 2 {
		t.Errorf("server hits = %d, want >= 2 (--no-cache must bypass the cache on search)", hits)
	}
}

func TestDefaultTargetDirIsCwd(t *testing.T) {
	got, err := resolveTargetDir("")
	if err != nil {
		t.Fatalf("resolveTargetDir: %v", err)
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	if got != wd {
		t.Errorf("resolveTargetDir(\"\") = %q, want cwd %q", got, wd)
	}

	// An explicit relative dir resolves to an absolute path.
	abs, err := resolveTargetDir("some/rel")
	if err != nil {
		t.Fatalf("resolveTargetDir rel: %v", err)
	}
	if !filepath.IsAbs(abs) {
		t.Errorf("resolveTargetDir(rel) = %q, want absolute", abs)
	}
}
