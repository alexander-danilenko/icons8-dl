# icons8-dl — AI agent rules

`icons8-dl` is a command-line tool that downloads icons from the Icons8 website
API. It is a Go rewrite of a Python tool. This file is the **authoritative
contract** for any AI agent (or human) changing this codebase. The constraints
below are non-negotiable and override any general preference for convenience.

## Non-negotiable constraints

1. **Standard library only.** This program depends on the Go standard library
   and nothing else. `go.mod` MUST have no `require` block and there MUST be no
   `go.sum`. Never run `go get`, never add a third-party import (`golang.org/x`
   included). This is enforced mechanically: `depguard` in `.golangci.yml`
   denies every non-stdlib import, and CI fails if `go mod tidy` adds a
   dependency. If a task seems to need a library, it does not — solve it with
   the standard library.

2. **Idiomatic Go only.** Follow Effective Go and the Go Code Review Comments.
   Code MUST be `gofmt`-clean (tabs, standard formatting). Prefer small
   packages by capability, small interfaces, explicit error returns, table-
   driven tests, and clear names over cleverness. No framework-style layering,
   no reflection tricks, no premature abstraction.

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

## Tools

- Use `rg` (ripgrep) instead of `grep`.
- Use `fd` instead of `find`.

## Commands

- Build: `go build ./...`
- Run: `go run . <style>...` (or `go run . list` / `go run . search <query>`)
- Test: `go test -race ./...`
- Lint: `golangci-lint run ./...`
- Format: `gofmt -w .`
- Release check: `goreleaser check` / `goreleaser release --snapshot --clean`

## Package map

The whole program is a single `package main` at the repo root — no `internal/`
tree. Code is split by file, not by package:

- `main.go` — bare entry point; holds the `version` var set by `-ldflags` and
  calls into `cli.go`.
- `cli.go` — flag parsing (one flag set for every command), subcommand dispatch
  (`list`/`search`/download), and run orchestration.
- `api.go` — Icons8 API domain types (`Icon`, `Platform`, and their response
  wrappers), icon-list and platforms pagination (`fetchAllIcons`,
  `fetchAllPlatforms`), and the on-disk SHA-256-keyed response cache
  (`cacheRead`/`cacheWrite`).
- `download.go` — filename sanitizing/resolution, the tuned download HTTP
  client, and parallel fetch (`downloadAll`).
- `output.go` — plain-text terminal output: a minimal download progress bar
  with UTF-8 success/error status glyphs, an indeterminate fetch throbber with a
  UTF-8 braille spin glyph (both terminal-gated, on stderr), and the platform
  table.

Clients are plain functions, not structs; base URLs and `*http.Client` are
passed as arguments (the test seam). Do not reintroduce `internal/` packages or
struct-with-methods "client" objects — the single-package, function-first shape
is intentional.

## Parity contract (with the original Python tool)

On-disk and contract artifacts are exact: downloaded PNG bytes, the icon
pagination/termination rules, and the SHA-256 cache key. Terminal rendering and
`--help` text are approximations — the standard library has no `rich`/`click`
equivalent, and reproducing them byte-for-byte would violate constraints 1 and
2. The TUI has been deliberately stripped to bare text: no ANSI color and no
summary table — just plain status lines, one minimal download progress bar, and
one indeterminate fetch throbber, both on stderr. The download bar carries UTF-8
success/error status glyphs (`✓`/`✗`) and a running total; the throbber carries
a UTF-8 braille spin glyph and a running page/item count while paginating the
API (icon pagination has no known total, so it spins rather than fills). Both
indicators are terminal-gated via a carriage-return-updated line, so redirected
or piped output never receives the glyphs or the escapes. When changing
behavior, preserve the exact on-disk artifacts; do not "restore" colors or a
summary box in the name of parity — these two indicators and their glyphs are
the only sanctioned non-ASCII output.

The **CLI surface has intentionally diverged** from the Python tool: style is a
required positional argument (multiple allowed), the default target directory is
the current directory, downloads nest under `<target>/<Title>/`, and `list` /
`search` subcommands expose the platforms endpoint. Do not "restore" the old
`--style` flag or Downloads-folder default in the name of parity.

The **per-session file logger has been intentionally removed.** The Python tool
wrote an `icons8-download-log-YYYYMMDD-HHMMSS.log` file into the target
directory; the Go tool does not create any log file. Detail is available on
demand via `--verbose`/`-v`, which streams newline-delimited JSON (`slog`
`JSONHandler`) to stderr. Do not "restore" the log file in the name of parity.

## Commits

Use [Conventional Commits](https://www.conventionalcommits.org/): `feat`,
`fix`, `docs`, `refactor`, `perf`, `test`, `chore`, `ci`, `build`. Use `!` or a
`BREAKING CHANGE:` footer for breaking changes.
