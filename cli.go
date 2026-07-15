// icons8-dl parses command-line arguments and runs the tool's commands:
// downloading icons for one or more styles, and listing/searching the available
// styles ("platforms") from the Icons8 website API.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// requestTimeout bounds every HTTP request.
const requestTimeout = 30 * time.Second

// exitInterrupted is the exit code after a Ctrl+C (SIGINT): 128 + signal number
// (2), the shell convention. It marks a user-aborted run as distinct from an
// error (exit 1), so the cancellation is not reported as a failure.
const exitInterrupted = 130

// sizeChoices are the accepted --size values (default is the last).
var sizeChoices = []string{"24", "48", "96", "192", "384", "512"}

// endpoints holds the API and image base URLs; overridable in tests.
type endpoints struct {
	apiBaseURL       string
	dlBaseURL        string
	platformsBaseURL string
}

// options are the resolved command-line flag values shared by every command.
type options struct {
	targetDir string
	size      string
	noCache   bool
	verbose   bool
}

// runMain wires the real endpoints and signal handling, then hands off to run.
// main() calls this so main.go stays a bare entry point.
func runMain(args []string, version string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return run(ctx, args, version, os.Stdout, os.Stderr, endpoints{
		apiBaseURL:       defaultBaseURL,
		dlBaseURL:        downloadBaseURL,
		platformsBaseURL: defaultPlatformsBaseURL,
	})
}

// run parses flags once, then dispatches to a subcommand or a download. All
// commands share the same flags, so --no-cache and --verbose apply uniformly.
// User output goes to stdout; the progress bar and verbose logs go to stderr.
func run(ctx context.Context, args []string, version string, stdout, stderr io.Writer, ep endpoints) int {
	opts, positional, code, done := parse(args, version, stdout, stderr)
	if done {
		return code
	}

	logger := newLogger(opts.verbose, stderr)

	// The first positional token selects the command; anything else is a set of
	// style codes to download.
	if len(positional) > 0 {
		switch positional[0] {
		case "list":
			return runList(ctx, stdout, stderr, ep, opts.noCache, logger.With("component", "api"))
		case "search":
			query := strings.TrimSpace(strings.Join(positional[1:], " "))
			if query == "" {
				fmt.Fprintln(stdout, "Error: search requires a query")
				return 1
			}
			return runSearch(ctx, stdout, stderr, ep, query, opts.noCache, logger.With("component", "api"))
		}
	}

	return runDownload(ctx, opts, positional, stdout, stderr, ep, logger)
}

// runDownload fetches and downloads icons for every requested style, each into
// its own title-named subdirectory of the target directory.
func runDownload(ctx context.Context, opts options, styles []string, stdout, stderr io.Writer, ep endpoints, logger *slog.Logger) int {
	if len(styles) == 0 {
		fmt.Fprintln(stdout, "Error: at least one style is required")
		return 1
	}

	baseTarget, err := resolveTargetDir(opts.targetDir)
	if err != nil {
		fmt.Fprintln(stdout, "Error: "+err.Error())
		return 1
	}

	// Validate every requested style against the live platform list before doing
	// any filesystem work, so a typo fails fast without creating a target
	// directory. The same list supplies human titles for directory naming, so
	// it is fetched only once.
	apiHTTP := apiHTTPClient()
	apiLog := logger.With("component", "api")
	cliLog := logger.With("component", "cli")
	platformsBar := newThrobber(stderr, "Fetching styles...")
	platforms, err := fetchAllPlatforms(ctx, apiHTTP, ep.platformsBaseURL, opts.noCache, apiLog, platformsBar.step)
	platformsBar.stop()
	if err != nil {
		if ctx.Err() != nil {
			return abort(stdout, cliLog)
		}
		fmt.Fprintln(stdout, "Error: could not fetch the style list to validate input: "+err.Error())
		return 1
	}
	if unknown := unknownStyles(styles, platforms); len(unknown) > 0 {
		fmt.Fprintln(stdout, "Error: unknown style(s): "+strings.Join(unknown, ", "))
		fmt.Fprintln(stdout, "Run 'icons8-dl list' to see every style, or 'icons8-dl search <query>' to find one.")
		return 1
	}
	titles := platformTitles(platforms)

	if err := os.MkdirAll(baseTarget, 0o755); err != nil {
		fmt.Fprintln(stdout, "Error: could not create target directory: "+err.Error())
		return 1
	}

	cliLog.Info("Starting download to: " + baseTarget)
	cliLog.Info(fmt.Sprintf("Parameters: size=%s, styles=%s",
		opts.size, strings.Join(styles, ",")))

	fmt.Fprintf(stdout, "Downloading to %s (size %spx)\n", baseTarget, opts.size)
	fmt.Fprintf(stdout, "Styles: %s\n", strings.Join(styles, ", "))

	sizeInt, _ := strconv.Atoi(opts.size) // validated in parse

	// Phase 1: fetch every style's icon list concurrently into one queue. Assembly
	// is all-or-nothing — the first failure aborts the whole run before anything is
	// downloaded.
	fetchBar := newThrobber(stderr, "Fetching icons...")
	queue, counts, err := assembleQueue(ctx, apiHTTP, ep.apiBaseURL, styles, titles, baseTarget, opts.noCache, apiLog, fetchBar.addPage)
	fetchBar.stop()
	if err != nil {
		if ctx.Err() != nil {
			return abort(stdout, cliLog)
		}
		fmt.Fprintln(stdout, "Error: could not fetch icons: "+err.Error())
		cliLog.Error("Queue assembly aborted: " + err.Error())
		return 1
	}

	// Report per-style counts in the requested order (assembly ran concurrently),
	// and remember the ordered titles for grouping the failure report.
	orderedTitles := make([]string, 0, len(styles))
	for _, style := range styles {
		title := style
		if t, ok := titles[style]; ok && t != "" {
			title = t
		}
		orderedTitles = append(orderedTitles, title)
		subdir := filepath.Join(baseTarget, safeStyleDir(title))
		fmt.Fprintf(stdout, "%s -> %s: %d icons\n", style, subdir, counts[style])
	}

	if len(queue) == 0 {
		fmt.Fprintln(stdout, "No icons found for the requested styles.")
		fmt.Fprintf(stdout, "\nDone: 0 downloaded, 0 failed -> %s\n", baseTarget)
		return 0
	}

	// Phase 2: download the whole queue in a single pass with one shared client
	// and one progress bar.
	bar := newProgressBar(stderr, len(queue))
	downloaded, failures := downloadAll(ctx, newDownloadClient(requestTimeout), ep.dlBaseURL,
		queue, sizeInt, logger.With("component", "download"), bar.add)
	bar.finish()

	// A Ctrl+C during the download pass cancels every in-flight request, so those
	// icons come back as failures. Report the interrupt cleanly instead of dumping
	// the cancelled downloads as a failure list.
	if ctx.Err() != nil {
		fmt.Fprintf(stdout, "Aborted: %d downloaded before interrupt -> %s\n", downloaded, baseTarget)
		cliLog.Info(fmt.Sprintf("Aborted by user (interrupt): %d downloaded", downloaded))
		return exitInterrupted
	}

	fmt.Fprintf(stdout, "\nDone: %d downloaded, %d failed -> %s\n", downloaded, len(failures), baseTarget)
	printFailures(stdout, failures, orderedTitles)
	cliLog.Info(fmt.Sprintf("Download completed: %d succeeded, %d failed", downloaded, len(failures)))
	return 0
}

// abort reports a clean user interrupt (Ctrl+C) and returns the SIGINT exit
// code. It is called when ctx has been cancelled, so the underlying
// context-cancelled errors are swallowed rather than surfaced as fetch failures.
func abort(stdout io.Writer, log *slog.Logger) int {
	fmt.Fprintln(stdout, "Aborted.")
	log.Info("Aborted by user (interrupt)")
	return exitInterrupted
}

// runList fetches every platform and prints it as a title-sorted table.
func runList(ctx context.Context, stdout, stderr io.Writer, ep endpoints, noCache bool, log *slog.Logger) int {
	bar := newThrobber(stderr, "Fetching styles...")
	platforms, err := fetchAllPlatforms(ctx, apiHTTPClient(), ep.platformsBaseURL, noCache, log, bar.step)
	bar.stop()
	if err != nil {
		fmt.Fprintln(stdout, "Error: could not fetch platforms: "+err.Error())
		return 1
	}
	printPlatforms(stdout, platforms)
	return 0
}

// runSearch prints the platforms whose code or title contains query
// (case-insensitive), sorted by title.
func runSearch(ctx context.Context, stdout, stderr io.Writer, ep endpoints, query string, noCache bool, log *slog.Logger) int {
	bar := newThrobber(stderr, "Fetching styles...")
	platforms, err := fetchAllPlatforms(ctx, apiHTTPClient(), ep.platformsBaseURL, noCache, log, bar.step)
	bar.stop()
	if err != nil {
		fmt.Fprintln(stdout, "Error: could not fetch platforms: "+err.Error())
		return 1
	}

	q := strings.ToLower(query)
	var matched []Platform
	for _, p := range platforms {
		if strings.Contains(strings.ToLower(p.APICode), q) ||
			strings.Contains(strings.ToLower(p.Title), q) {
			matched = append(matched, p)
		}
	}

	if len(matched) == 0 {
		fmt.Fprintln(stdout, "No platforms match: "+query)
		return 0
	}
	printPlatforms(stdout, matched)
	return 0
}

// parse builds the flag set and validates flags for every command, gathering
// positional arguments (the command and/or style codes). Flags and positionals
// may interleave. When done is true the caller should return code immediately
// (help, version, or a validation error).
func parse(args []string, version string, stdout, stderr io.Writer) (opts options, positional []string, code int, done bool) {
	fs := flag.NewFlagSet("icons8-dl", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var showVersion bool
	fs.StringVar(&opts.targetDir, "target-directory", "", "Target directory for downloaded icons")
	fs.StringVar(&opts.targetDir, "d", "", "Target directory for downloaded icons (shorthand)")
	fs.StringVar(&opts.size, "size", "512", "Icon size")
	fs.StringVar(&opts.size, "s", "512", "Icon size (shorthand)")
	fs.BoolVar(&opts.noCache, "no-cache", false, "Disable response caching")
	fs.BoolVar(&opts.noCache, "C", false, "Disable response caching (shorthand)")
	fs.BoolVar(&opts.verbose, "verbose", false, "Enable verbose logging to stderr")
	fs.BoolVar(&opts.verbose, "v", false, "Enable verbose logging to stderr (shorthand)")
	fs.BoolVar(&showVersion, "version", false, "Show version and exit")
	fs.Usage = func() { usage(stderr) }

	// The flag package stops at the first non-flag token and does not permute.
	// Parse iteratively so flags and positional arguments can interleave.
	rest := args
	for len(rest) > 0 {
		if err := fs.Parse(rest); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return opts, nil, 0, true // -h/--help already printed usage
			}
			return opts, nil, 2, true // usage error
		}
		rest = fs.Args()
		if len(rest) == 0 {
			break
		}
		positional = append(positional, rest[0])
		rest = rest[1:]
	}

	if showVersion {
		fmt.Fprintf(stdout, "icons8-dl, version %s\n", version)
		return opts, nil, 0, true
	}

	if !validSize(opts.size) {
		fmt.Fprintf(stderr, "Error: invalid value for --size: %q (choose from %s)\n",
			opts.size, "24, 48, 96, 192, 384, 512")
		return opts, nil, 2, true
	}

	return opts, positional, 0, false
}

func validSize(size string) bool {
	return slices.Contains(sizeChoices, size)
}

// safeStyleDir turns a style title or code into a single safe path component.
// It sanitizes filesystem-unsafe characters and neutralizes "." / ".." so a
// user-supplied style code can never resolve the download directory outside the
// target directory.
func safeStyleDir(name string) string {
	s := sanitizeFilename(name)
	if s == "" || s == "." || s == ".." {
		return "_"
	}
	return s
}

// resolveTargetDir returns the absolute target directory, defaulting to the
// current working directory when none is given.
func resolveTargetDir(targetDir string) (string, error) {
	if targetDir == "" {
		dir, err := os.Getwd()
		if err != nil {
			return "", fmt.Errorf("could not determine current directory: %w", err)
		}
		return dir, nil
	}
	abs, err := filepath.Abs(targetDir)
	if err != nil {
		return "", fmt.Errorf("could not resolve target directory: %w", err)
	}
	return abs, nil
}

// apiHTTPClient returns the HTTP client used for API (icon-list and platforms)
// requests, bounded by a whole-operation timeout. Downloads use a separately
// tuned client (see newDownloadClient).
func apiHTTPClient() *http.Client {
	return &http.Client{Timeout: requestTimeout}
}

// newLogger returns a logger that streams newline-delimited JSON records to
// stderr when verbose is set, and otherwise drops everything. JSON lines are
// natively consumable by jq, journald, and log shippers (Loki, ELK, etc.).
func newLogger(verbose bool, stderr io.Writer) *slog.Logger {
	if verbose {
		return slog.New(slog.NewJSONHandler(stderr, nil)) // JSONHandler defaults to INFO
	}
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

// unknownStyles returns the requested style codes that do not match any
// platform apiCode (exact, case-sensitive), preserving the input order.
func unknownStyles(styles []string, platforms []Platform) []string {
	valid := make(map[string]bool, len(platforms))
	for _, p := range platforms {
		valid[p.APICode] = true
	}
	var unknown []string
	for _, s := range styles {
		if !valid[s] {
			unknown = append(unknown, s)
		}
	}
	return unknown
}

// platformTitles maps each platform apiCode to its human title, used for
// directory naming.
func platformTitles(platforms []Platform) map[string]string {
	titles := make(map[string]string, len(platforms))
	for _, p := range platforms {
		titles[p.APICode] = p.Title
	}
	return titles
}

func usage(w io.Writer) {
	fmt.Fprint(w, `icons8-dl - download icons from Icons8.com

Usage:
  icons8-dl <style>... [options]   Download icons for one or more styles
  icons8-dl list                   List every available style (code + title)
  icons8-dl search <query>         Search styles by code or title

Options (apply to every command):
  -d, --target-directory <dir>   Target directory (default: current directory)
  -s, --size <size>              Icon size: 24, 48, 96, 192, 384, 512 (default: 512)
  -C, --no-cache                 Disable response caching
  -v, --verbose                  Enable verbose logging to stderr
      --version                  Show version and exit
  -h, --help                     Show this help and exit

Each style downloads into its own <target>/<Title>/ subdirectory. Use
'icons8-dl list' to discover style codes.
`)
}
