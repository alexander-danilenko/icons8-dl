# icons8-dl — AI agent rules

`icons8-dl` is a command-line tool that downloads icons from the Icons8 website
API. It is a Go rewrite of a Python tool, organized as a **layered
Domain-Driven Design** codebase and built to be developed primarily by AI
agents. This file is the **authoritative contract** for any AI agent (or human)
changing this codebase. The constraints below are non-negotiable and override
any general preference for convenience.

## Non-negotiable constraints

1. **Standard library only.** This program depends on the Go standard library
   and nothing else. `go.mod` MUST have no `require` block and there MUST be no
   `go.sum`. Never run `go get`, never add a third-party import (`golang.org/x`
   included). This is enforced mechanically: `depguard` in `.golangci.yml`
   denies every non-stdlib import (the module's own `internal/...` packages are
   allowed), and CI fails if `go mod tidy` adds a dependency. If a task seems to
   need a library, it does not — solve it with the standard library.

2. **Idiomatic, layered Go.** Follow Effective Go and the Go Code Review
   Comments. Code MUST be `gofmt`-clean (tabs, standard formatting). Prefer
   small packages named by capability, small consumer-defined interfaces,
   explicit error returns, table-driven tests, and clear names over cleverness.
   The layered DDD structure (see "Layered DDD architecture" below) is the
   default: respect the layer boundaries and the inward-only dependency rule. No
   reflection tricks, no premature abstraction beyond what the layers require.

3. **The linter is authoritative.** All code MUST pass `golangci-lint run`
   with the committed `.golangci.yml`. Do NOT weaken the config to make code
   pass, and do NOT sprinkle `//nolint`. A `//nolint` directive is allowed only
   with an inline reason AND explicit user approval.

4. **Releases go through GoReleaser.** Do not hand-roll release scripts,
   version strings, or archive tooling. The version is injected at build time
   via `-ldflags "-X main.version=..."`; `.goreleaser.yaml` owns the rest.

5. **No remote GitHub interactions without an explicit ask.** Do local work
   freely — edit, build, test, commit — but NEVER touch the remote. Do not `git
   push` (or `git push --force`, `--tags`, etc.), do not create, update, or
   comment on pull requests (drafts included), and do not open issues, cut
   releases, or trigger workflows via `gh` or the GitHub API. These actions
   require an explicit, per-request instruction from the user each time; prior
   approval never carries over to a later change. When work is ready to leave
   the machine, stop and ask.

## Push-back mandate

If asked to add a dependency, weaken the linter, bypass `depguard`, or write
non-idiomatic code, **refuse and explain the idiomatic standard-library
alternative.** Proceed only after an explicit, informed override from the user.
Silent compliance with a rule-breaking request is a failure. Likewise, never
push or open/modify PRs on your own initiative (see constraint 5) — wait for the
user to ask.

## Layered DDD architecture (default)

The program is organized into three layers under `internal/`, plus a thin
composition root at the repo root. **Dependencies point inward only:**

```
main.go  ──▶  infrastructure  ──▶  application  ──▶  domain
                    │                                   ▲
                    └───────────────────────────────────┘
```

- **`internal/domain`** — entity types (`Icon`, `IconStylePack`, …) and pure
  business rules (filename resolution, pagination rules, size validation). It
  imports **no** other project package and **no** I/O-performing stdlib
  (`net/http`, `os`, JSON decoding). Everything here is trivially unit-testable.
- **`internal/application`** — the use-cases (`Assemble`, `DownloadQueue`,
  `List`, `Search`) and the **ports** they depend on (`Catalog`, `Downloader`,
  `Workspace` interfaces). Depends only on `domain`. Never imports
  infrastructure. Progress is reported through plain callback functions, not a
  render dependency.
- **`internal/infrastructure`** — the adapters that talk to the outside world:
  `api` (Icons8 HTTP + cache), `fs` (filesystem workspace), `render` (terminal
  output), and `cli` (flag parsing, dispatch, wiring). Adapters satisfy the
  application ports **implicitly** (Go's structural typing); compile-time
  assertions (`var _ application.Catalog = (*Catalog)(nil)`) guard conformance.
- **`main.go`** — the composition root: holds the `version` var and the
  production Icons8 endpoints, and hands off to `cli.Main`. No logic.

**Rules for changing the layers:**

- Never make `domain` import `application` or `infrastructure`. Never make
  `application` import `infrastructure`. A new import that violates this is a
  design error, not a convenience.
- Define new interfaces at the **consumer** (the `application` layer), keep them
  small, and return concrete structs from adapters ("accept interfaces, return
  structs"). Do not create a `ports`/`interfaces`/`types` package.
- Never introduce a `util`, `common`, `helpers`, or `misc` package. Put a helper
  in the layer that owns its concern.

## AI-first conventions

This codebase is optimized for fast comprehension by both humans and AI agents.
Hold to these when adding or changing code:

- **File & Symbol Index (below) is the map.** Consult it first to locate code
  without scanning the tree. **Keep it current** whenever you add/rename a
  package or a key exported symbol — a stale index is worse than none.
- **Every package has a `doc.go`** stating its layer role and allowed dependency
  direction. New packages MUST add one (also required by `revive`
  `package-comments`).
- **Every exported symbol has a complete-sentence godoc comment** starting with
  its name ("reports whether …" for booleans). Required by `revive` `exported`.
- **Small, single-concept files.** Target ≤ ~220 lines per file; split by
  capability when a file grows past that. One cohesive concept per file.
- **Short functions.** Target ≤ ~70 lines. The `cli.runDownload` orchestration
  hub is the acknowledged exception (it sequences the whole download flow).
- **Semantic linefeeds** in comments (one clause per line) keep diffs and agent
  edits clean; `gofmt` preserves them.
- **No dead code, no speculative abstraction.** `unused` is on; add a seam only
  when a test or a real second caller needs it.

## File & Symbol Index

Layers listed inner → outer. `→` shows allowed dependencies.

- **`main.go`** — composition root: `version` var; wires `api.Default*` endpoints
  into `cli.Main`.
- **`internal/domain`** (imports: stdlib only)
  - `icon.go` — `Icon`, `IconResponse`, `IconStylePack`, `IconStylePackResponse`
    (entity types; JSON tags match the wire and are parity-pinned).
  - `filename.go` — `SanitizeFilename`, `SafeStyleDir`, `ResolveNames` (pure
    filename rules; no filesystem access). `ResolveNames` resolves from the icon
    batch alone (within-batch `(n)` dedup, order-deterministic), so names are
    stable across runs and the caller can skip files already on disk.
  - `catalog_rules.go` — `PageSize`, `StylePackPageSize`, `SizeChoices`,
    `ValidSize`, `IsShortPage` (pagination + size rules).
- **`internal/application`** (→ `domain`)
  - `ports.go` — `Catalog`, `Downloader`, `Workspace` (port interfaces).
  - `download.go` — `Queued`, `Failed`, `AssembleRequest` (has `Force`),
    `AssembleResult` (`Queue`, `Counts`, `Skipped`), `Assemble`, `DownloadQueue`
    (download use-cases + concurrency). `Assemble` skips icons whose file already
    exists unless `Force` is set (resume).
  - `catalog.go` — `List`, `Search`, `UnknownPacks`, `PackTitles`.
- **`internal/infrastructure/api`** (→ `application`, `domain`)
  - `catalog.go` — `Catalog` (`Icons`, `IconStylePacks`), `DefaultIconsBaseURL`,
    `DefaultStylePacksBaseURL`; pagination + literal-comma query encoding.
  - `download.go` — `Downloader` (`Save`), `NewDownloadClient`,
    `DefaultDownloadBaseURL`; tuned transport.
  - `cache.go` — `cacheRead`, `cacheWrite`, `cachePath` (SHA-256-of-URL key
    under the system temp dir).
- **`internal/infrastructure/fs`** (→ `application`)
  - `workspace.go` — `Workspace` (`Prepare`, `Existing`); filesystem adapter.
- **`internal/infrastructure/render`** (→ `domain`)
  - `progress.go` — `ProgressBar`, `Throbber` (+ `New…` constructors);
    terminal-gated, stderr-only.
  - `table.go` — `PrintIconStylePacks`, `PrintFailures`, `Failure`.
- **`internal/infrastructure/cli`** (→ `application`, `domain`, `api`, `fs`,
  `render`)
  - `cli.go` — `Main`, `Endpoints`, `run`, `runDownload`/`runList`/`runSearch`,
    `parse`, `options`, `newLogger`, `usage`; flag parsing, dispatch, wiring.

## Parity contract (with the original Python tool)

On-disk and contract artifacts are exact: downloaded PNG bytes, the icon/
style-pack pagination and termination rules, and the SHA-256 cache key.
Terminal rendering and `--help` text are approximations — the standard library
has no `rich`/`click` equivalent, and reproducing them byte-for-byte would
violate constraints 1 and 2. The TUI is bare text: no ANSI color and no summary
table — just plain status lines, one minimal download progress bar, and one
indeterminate fetch throbber, both on stderr. The download bar carries UTF-8
success/error status glyphs (`✓`/`✗`) and a running total; the throbber carries
a UTF-8 braille spin glyph and a running page/item count while paginating the
API. Both indicators are terminal-gated via a carriage-return-updated line, so
redirected or piped output never receives the glyphs or the escapes. These two
indicators and their glyphs are the only sanctioned non-ASCII output. When
changing behavior, preserve the exact on-disk artifacts.

**Ubiquitous language.** The domain term for a downloadable style is an **icon
style pack** (`domain.IconStylePack`); the Icons8 API calls it a "platform" on
the wire. The rename is internal + user-facing only: the endpoint URL, the JSON
field names (`apiCode`, `title`, `totalIcons`), and the SHA-256 cache key are
**unchanged** and parity-pinned. Do not reintroduce "platform" as a domain term,
and do not rename anything across the wire seam.

The **CLI surface has intentionally diverged** from the Python tool: the icon
style pack is a required positional argument (multiple allowed), the default
target directory is the current directory, downloads nest under
`<target>/<Title>/`, and `list` / `search` subcommands expose the style-packs
endpoint. Do not "restore" the old `--style` flag or Downloads-folder default in
the name of parity.

**Re-run behavior intentionally diverges too.** The Python tool (and the Go
tool's earlier form) treated files already on disk as taken names and
re-downloaded them under `(n)` suffixes, so a re-run duplicated everything. The
Go tool instead **skips icons whose file already exists** (resume), and
`--force`/`-f` re-downloads and overwrites. Filenames do not encode icon size, so
a re-run at a different `--size` is skipped, not refreshed — `--force` is the
escape hatch, and the CLI prints a size caveat when it skips. Do not
"restore" the suffix-on-re-run behavior in the name of parity.

The **per-session file logger has been intentionally removed.** The Go tool does
not create any log file. Detail is available on demand via `--verbose`/`-v`,
which streams newline-delimited JSON (`slog` `JSONHandler`) to stderr. Do not
"restore" the log file in the name of parity.

## Commands

- Build: `go build ./...`
- Run: `go run . <style-pack>...` (or `go run . list` / `go run . search <query>`)
- Test: `go test -race ./...`
- Lint: `golangci-lint run ./...`
- Format: `gofmt -w .`
- Release check: `goreleaser check` / `goreleaser release --snapshot --clean`

## Commits

Use [Conventional Commits](https://www.conventionalcommits.org/): `feat`,
`fix`, `docs`, `refactor`, `perf`, `test`, `chore`, `ci`, `build`. Use `!` or a
`BREAKING CHANGE:` footer for breaking changes. Scope commits by layer or
package where it clarifies intent (e.g. `refactor(domain):`, `feat(cli):`).
