# 🚀 icons8-dl

A fast, dependency-free command-line tool for downloading icons from
[Icons8.com](https://icons8.com). Filter by icon style pack, download in
parallel, and organize your icon collection with ease. Written in Go using
**only the standard library** — it ships as a single static binary with no
runtime to install.

## ✨ Features

- 🎨 **Icon Style Pack Filtering**: Download icons filtered by a specific icon style pack
- 📥 **Parallel Downloads**: Fast, automatic parallelism — no configuration needed
- 💾 **Smart Caching**: Response caching to minimize API calls on repeat runs
- ⏭️ **Resumable Downloads**: Re-runs skip icons already on disk (`--force` to re-download)
- 📂 **Organized Output**: Each icon style pack nests under its own `<target>/<Title>/` subdirectory
- 🎯 **Multiple Sizes**: 24px, 48px, 96px, 192px, 384px, or 512px
- 📊 **Progress Tracking**: A spin throbber while fetching API pages plus a minimal progress bar while downloading (both printed to stderr, shown only in a terminal) and a one-line summary
- 📝 **Verbose Mode**: `--verbose` streams detailed JSON logs to stderr (pipe to `jq`, journald, or any log shipper)
- 🛡️ **Filename Conflict Resolution**: Auto-handles duplicate filenames
- 🖼️ **PNG Format**: Downloads PNG format icons (free format on Icons8)
- 📦 **Single Binary**: No dependencies, no interpreter — just one executable

> [!WARNING]
>
> - This tool uses the public, undocumented Icons8 website API (not the official
>   Icons8 API).
> - No API token is required or supported.
> - **Only icons can be downloaded** — illustrations, stock photos, and other
>   content types are not supported.
> - Downloads are limited to PNG format only.

## 📦 Installation

### Option 1: Prebuilt binary (Recommended)

Download the archive for your OS/architecture from the
[latest release](https://github.com/alexander-danilenko/icons8-dl/releases/latest),
extract it, and put the `icons8-dl` binary somewhere on your `PATH`.

### Option 2: Using `go install`

Requires Go 1.26 or newer:

```bash
go install github.com/alexander-danilenko/icons8-dl@latest
```

This installs the `icons8-dl` binary into `$(go env GOPATH)/bin`.

## 🎯 Usage

### 📥 Basic Usage

Download icons for one or more icon style packs. The icon style pack is a
**positional argument** (its code), and each one downloads into its own
`<target>/<Title>/` subdirectory:

```bash
icons8-dl ios                  # one icon style pack
icons8-dl ios material fluency # several at once
```

By default, icons are saved under the **current directory**. Use `-d` to choose
another target:

```bash
icons8-dl ios -d ~/icons
```

### 🗂️ Listing and Searching Icon Style Packs

The `list` and `search` subcommands read the live Icons8 style-packs endpoint
and print each icon style pack's **code** (used for downloading) and **title**
(used for the directory name):

```bash
icons8-dl list             # every available icon style pack
icons8-dl search windows   # packs whose code or title matches "windows"
```

### ⚙️ Command Options

Options apply to every command (download, `list`, and `search`) and may appear
before, between, or after positional arguments. `--size`, `--target-directory`,
and `--force` are only meaningful for downloads; `--no-cache` and `--verbose`
affect all three:

|               Option | Short | Description                                                         |
| -------------------: | ----- | ------------------------------------------------------------------- |
| `--target-directory` | `-d`  | Target directory for downloaded icons (default: current directory)  |
|             `--size` | `-s`  | Icon size: `24`, `48`, `96`, `192`, `384`, or `512` (default: `512`)|
|            `--force` | `-f`  | Re-download and overwrite files that already exist                  |
|         `--no-cache` | `-C`  | Disable response caching                                            |
|          `--verbose` | `-v`  | Stream verbose JSON logs to stderr                                  |
|          `--version` |       | Show version and exit                                               |
|             `--help` |       | Show help message and exit                                          |

By default a re-run **skips icons already on disk**, so an interrupted download
resumes where it left off and finished packs cost nothing. Because filenames
don't encode icon size, a file downloaded at one `--size` is skipped rather than
refreshed at another — use `--force` to re-download and overwrite.

### 🔍 Finding Icon Style Pack Codes

The quickest way is `icons8-dl list` (or `icons8-dl search <term>`), which prints
every icon style pack code live from the API.

You can also find a code from the Icons8 website — when browsing icons by style
on [Icons8.com](https://icons8.com), the value is embedded in the URL:

- **URL format**: `https://icons8.com/icons/all--style-<STYLE_VALUE>`
- **Example**: `https://icons8.com/icons/all--style-fluency` → use `fluency` as
  the style value

### ⬇️ Downloading All Icon Style Packs

To download every icon style pack automatically, pipe the codes from
`icons8-dl list` (its first column) into a download loop. Each pack already nests
under its own `<target>/<Title>/` subdirectory, so the snippets below point every
download at a single base directory.

**Linux/macOS (Bash):**

```bash
icons8-dl list | tail -n +2 | awk '{print $1}' | while read -r id; do icons8-dl "$id" -d ./icons; done
```

**Windows (PowerShell):**

```powershell
icons8-dl list | Select-Object -Skip 1 | ForEach-Object { icons8-dl ($_ -split '\s+')[0] -d .\icons }
```

## 🛠️ Development

This project uses **only the Go standard library** — there are no third-party
dependencies, and there never will be (this is enforced by `depguard` and CI).
See [CLAUDE.md](./CLAUDE.md) for the full contributor contract.

```bash
go build ./...            # build
go test -race ./...       # test
golangci-lint run ./...   # lint (strict, standard-library-only)
goreleaser check          # validate the release config
```

## 🤝 Contributing

Contributions are welcome! Please keep the standard-library-only and idiomatic-Go
constraints in [CLAUDE.md](./CLAUDE.md) in mind, and feel free to submit a Pull
Request.

## 📄 License

This project is licensed under the MIT License — see the [LICENSE](./LICENSE)
file for details.

## 🙏 Acknowledgments

- [Icons8](https://icons8.com) for providing the API and icons
- ❤️ All contributors who help improve this project!

## 💬 Support

If you encounter any issues, have questions, or would like to request a feature,
please [open an issue](https://github.com/alexander-danilenko/icons8-dl/issues)
on GitHub.
