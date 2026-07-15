package cli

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
	"strconv"
	"strings"
	"time"

	"github.com/alexander-danilenko/icons8-dl/internal/application"
	"github.com/alexander-danilenko/icons8-dl/internal/domain"
	"github.com/alexander-danilenko/icons8-dl/internal/infrastructure/api"
	"github.com/alexander-danilenko/icons8-dl/internal/infrastructure/fs"
	"github.com/alexander-danilenko/icons8-dl/internal/infrastructure/render"
)

// requestTimeout bounds every HTTP request.
const requestTimeout = 30 * time.Second

// exitInterrupted is the exit code after a Ctrl+C (SIGINT): 128 + signal number
// (2), the shell convention. It marks a user-aborted run as distinct from an
// error (exit 1), so the cancellation is not reported as a failure.
const exitInterrupted = 130

// Endpoints holds the API and image base URLs; overridable in tests.
type Endpoints struct {
	IconsBaseURL      string
	DownloadBaseURL   string
	StylePacksBaseURL string
}

// options are the resolved command-line flag values shared by every command.
type options struct {
	targetDir string
	size      string
	noCache   bool
	verbose   bool
	force     bool
}

// Main wires the real signal handling and hands off to run. It is the process
// entry point called by package main, which supplies the production endpoints.
func Main(args []string, version string, stdout, stderr io.Writer, ep Endpoints) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return run(ctx, args, version, stdout, stderr, ep)
}

// run parses flags once, then dispatches to a subcommand or a download. All
// commands share the same flags, so --no-cache and --verbose apply uniformly.
// User output goes to stdout; the progress bar and verbose logs go to stderr.
func run(ctx context.Context, args []string, version string, stdout, stderr io.Writer, ep Endpoints) int {
	opts, positional, code, done := parse(args, version, stdout, stderr)
	if done {
		return code
	}

	logger := newLogger(opts.verbose, stderr)

	// The first positional token selects the command; anything else is a set of
	// style-pack codes to download.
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

// runDownload fetches and downloads icons for every requested style pack, each
// into its own title-named subdirectory of the target directory.
func runDownload(ctx context.Context, opts options, packs []string, stdout, stderr io.Writer, ep Endpoints, logger *slog.Logger) int {
	if len(packs) == 0 {
		fmt.Fprintln(stdout, "Error: at least one style is required")
		return 1
	}

	baseTarget, err := resolveTargetDir(opts.targetDir)
	if err != nil {
		fmt.Fprintln(stdout, "Error: "+err.Error())
		return 1
	}

	apiLog := logger.With("component", "api")
	cliLog := logger.With("component", "cli")
	cat := &api.Catalog{
		HTTP:              apiHTTPClient(),
		IconsBaseURL:      ep.IconsBaseURL,
		StylePacksBaseURL: ep.StylePacksBaseURL,
		NoCache:           opts.noCache,
		Log:               apiLog,
	}
	ws := fs.Workspace{}

	// Validate every requested pack against the live style-pack list before doing
	// any filesystem work, so a typo fails fast without creating a target
	// directory. The same list supplies human titles for directory naming, so it
	// is fetched only once.
	packsBar := render.NewThrobber(stderr, "Fetching styles...")
	stylePacks, err := application.List(ctx, cat, packsBar.Step)
	packsBar.Stop()
	if err != nil {
		if ctx.Err() != nil {
			return abort(stdout, cliLog)
		}
		fmt.Fprintln(stdout, "Error: could not fetch the style list to validate input: "+err.Error())
		return 1
	}
	if unknown := application.UnknownPacks(packs, stylePacks); len(unknown) > 0 {
		fmt.Fprintln(stdout, "Error: unknown style(s): "+strings.Join(unknown, ", "))
		fmt.Fprintln(stdout, "Run 'icons8-dl list' to see every style, or 'icons8-dl search <query>' to find one.")
		return 1
	}
	titles := application.PackTitles(stylePacks)

	if err := os.MkdirAll(baseTarget, 0o755); err != nil {
		fmt.Fprintln(stdout, "Error: could not create target directory: "+err.Error())
		return 1
	}

	cliLog.Info("Starting download to: " + baseTarget)
	cliLog.Info(fmt.Sprintf("Parameters: size=%s, styles=%s", opts.size, strings.Join(packs, ",")))

	fmt.Fprintf(stdout, "Downloading to %s (size %spx)\n", baseTarget, opts.size)
	fmt.Fprintf(stdout, "Styles: %s\n", strings.Join(packs, ", "))

	sizeInt, _ := strconv.Atoi(opts.size) // validated in parse

	// Phase 1: fetch every pack's icon list concurrently into one queue. Assembly
	// is all-or-nothing — the first failure aborts before anything is downloaded.
	fetchBar := render.NewThrobber(stderr, "Fetching icons...")
	assembled, err := application.Assemble(ctx, cat, ws,
		application.AssembleRequest{Packs: packs, Titles: titles, BaseTarget: baseTarget, Force: opts.force}, fetchBar.AddPage)
	fetchBar.Stop()
	if err != nil {
		if ctx.Err() != nil {
			return abort(stdout, cliLog)
		}
		fmt.Fprintln(stdout, "Error: could not fetch icons: "+err.Error())
		cliLog.Error("Queue assembly aborted: " + err.Error())
		return 1
	}

	// Report per-pack counts in the requested order (assembly ran concurrently),
	// and remember the ordered titles for grouping the failure report.
	orderedTitles := make([]string, 0, len(packs))
	for _, pack := range packs {
		title := pack
		if t, ok := titles[pack]; ok && t != "" {
			title = t
		}
		orderedTitles = append(orderedTitles, title)
		subdir := filepath.Join(baseTarget, domain.SafeStyleDir(title))
		fmt.Fprintf(stdout, "%s -> %s: %d icons\n", pack, subdir, assembled.Counts[pack])
	}

	if len(assembled.Queue) == 0 {
		if assembled.Skipped > 0 {
			fmt.Fprintf(stdout, "All %d icon(s) already downloaded; nothing to do (use --force to re-download).\n", assembled.Skipped)
		} else {
			fmt.Fprintln(stdout, "No icons found for the requested styles.")
		}
		fmt.Fprintf(stdout, "\nDone: 0 downloaded, 0 failed, %d skipped -> %s\n", assembled.Skipped, baseTarget)
		return 0
	}

	// Some icons already exist on disk and were left in place. Their size is not
	// encoded in the filename, so a prior download at a different --size looks
	// identical; --force re-downloads them.
	if assembled.Skipped > 0 {
		fmt.Fprintf(stdout, "Skipping %d already-downloaded file(s); they may be a different size — use --force to re-download.\n", assembled.Skipped)
	}

	// Phase 2: download the whole queue in a single pass with one shared client
	// and one progress bar.
	dl := &api.Downloader{
		HTTP:    api.NewDownloadClient(requestTimeout),
		BaseURL: ep.DownloadBaseURL,
		Log:     logger.With("component", "download"),
	}
	bar := render.NewProgressBar(stderr, len(assembled.Queue))
	downloaded, failures := application.DownloadQueue(ctx, dl, assembled.Queue, sizeInt, bar.Add)
	bar.Finish()

	// A Ctrl+C during the download pass cancels every in-flight request, so those
	// icons come back as failures. Report the interrupt cleanly instead of dumping
	// the cancelled downloads as a failure list.
	if ctx.Err() != nil {
		fmt.Fprintf(stdout, "Aborted: %d downloaded before interrupt -> %s\n", downloaded, baseTarget)
		cliLog.Info(fmt.Sprintf("Aborted by user (interrupt): %d downloaded", downloaded))
		return exitInterrupted
	}

	fmt.Fprintf(stdout, "\nDone: %d downloaded, %d failed, %d skipped -> %s\n", downloaded, len(failures), assembled.Skipped, baseTarget)
	render.PrintFailures(stdout, renderFailures(failures), orderedTitles)
	cliLog.Info(fmt.Sprintf("Download completed: %d succeeded, %d failed", downloaded, len(failures)))
	return 0
}

// renderFailures adapts application failures into the render layer's value type.
func renderFailures(failures []application.Failed) []render.Failure {
	out := make([]render.Failure, len(failures))
	for i, f := range failures {
		out[i] = render.Failure{Pack: f.Pack, Icon: f.Icon}
	}
	return out
}

// abort reports a clean user interrupt (Ctrl+C) and returns the SIGINT exit
// code. It is called when ctx has been cancelled, so the underlying
// context-cancelled errors are swallowed rather than surfaced as fetch failures.
func abort(stdout io.Writer, log *slog.Logger) int {
	fmt.Fprintln(stdout, "Aborted.")
	log.Info("Aborted by user (interrupt)")
	return exitInterrupted
}

// runList fetches every style pack and prints it as a title-sorted table.
func runList(ctx context.Context, stdout, stderr io.Writer, ep Endpoints, noCache bool, log *slog.Logger) int {
	cat := &api.Catalog{HTTP: apiHTTPClient(), StylePacksBaseURL: ep.StylePacksBaseURL, NoCache: noCache, Log: log}
	bar := render.NewThrobber(stderr, "Fetching styles...")
	packs, err := application.List(ctx, cat, bar.Step)
	bar.Stop()
	if err != nil {
		fmt.Fprintln(stdout, "Error: could not fetch platforms: "+err.Error())
		return 1
	}
	render.PrintIconStylePacks(stdout, packs)
	return 0
}

// runSearch prints the style packs whose code or title contains query
// (case-insensitive), sorted by title.
func runSearch(ctx context.Context, stdout, stderr io.Writer, ep Endpoints, query string, noCache bool, log *slog.Logger) int {
	cat := &api.Catalog{HTTP: apiHTTPClient(), StylePacksBaseURL: ep.StylePacksBaseURL, NoCache: noCache, Log: log}
	bar := render.NewThrobber(stderr, "Fetching styles...")
	matched, err := application.Search(ctx, cat, query, bar.Step)
	bar.Stop()
	if err != nil {
		fmt.Fprintln(stdout, "Error: could not fetch platforms: "+err.Error())
		return 1
	}

	if len(matched) == 0 {
		fmt.Fprintln(stdout, "No platforms match: "+query)
		return 0
	}
	render.PrintIconStylePacks(stdout, matched)
	return 0
}

// parse builds the flag set and validates flags for every command, gathering
// positional arguments (the command and/or style-pack codes). Flags and
// positionals may interleave. When done is true the caller should return code
// immediately (help, version, or a validation error).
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
	fs.BoolVar(&opts.force, "force", false, "Re-download and overwrite files that already exist")
	fs.BoolVar(&opts.force, "f", false, "Re-download and overwrite files that already exist (shorthand)")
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

	if !domain.ValidSize(opts.size) {
		fmt.Fprintf(stderr, "Error: invalid value for --size: %q (choose from %s)\n",
			opts.size, strings.Join(domain.SizeChoices, ", "))
		return opts, nil, 2, true
	}

	return opts, positional, 0, false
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

// apiHTTPClient returns the HTTP client used for API (icon-list and style-pack)
// requests, bounded by a whole-operation timeout. Downloads use a separately
// tuned client (see api.NewDownloadClient).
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

func usage(w io.Writer) {
	fmt.Fprint(w, `icons8-dl - download icons from Icons8.com

Usage:
  icons8-dl <style-pack>... [options]   Download icons for one or more style packs
  icons8-dl list                        List every available icon style pack (code + title)
  icons8-dl search <query>              Search icon style packs by code or title

Options (apply to every command):
  -d, --target-directory <dir>   Target directory (default: current directory)
  -s, --size <size>              Icon size: 24, 48, 96, 192, 384, 512 (default: 512)
  -C, --no-cache                 Disable response caching
  -f, --force                    Re-download and overwrite files that already exist
  -v, --verbose                  Enable verbose logging to stderr
      --version                  Show version and exit
  -h, --help                     Show this help and exit

Each icon style pack downloads into its own <target>/<Title>/ subdirectory. Use
'icons8-dl list' to discover style-pack codes.
`)
}
