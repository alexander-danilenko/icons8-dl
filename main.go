// Command icons8-dl downloads icons from the Icons8 website API.
//
// main.go is the composition root: it holds the build-time version and the
// production Icons8 endpoints, and hands off to the cli inbound adapter. All
// program logic lives under internal/ in the domain, application, and
// infrastructure layers.
package main

import (
	"os"
	"runtime/debug"

	"github.com/alexander-danilenko/icons8-dl/internal/infrastructure/api"
	"github.com/alexander-danilenko/icons8-dl/internal/infrastructure/cli"
)

// version is injected at build time via -ldflags "-X main.version=...".
// GoReleaser sets it to the git tag; it defaults to "dev" for local builds.
var version = "dev"

// resolveVersion returns the GoReleaser-injected version when present, and
// otherwise falls back to the module version Go embeds. A `go install
// module@vX.Y.Z` build reports its tag; a build from VCS reports a
// pseudo-version (commit + dirty state); only builds with no embedded
// version info fall through to the "dev" literal.
func resolveVersion() string {
	if version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return version
}

func main() {
	os.Exit(cli.Main(os.Args[1:], resolveVersion(), os.Stdout, os.Stderr, cli.Endpoints{
		IconsBaseURL:      api.DefaultIconsBaseURL,
		DownloadBaseURL:   api.DefaultDownloadBaseURL,
		StylePacksBaseURL: api.DefaultStylePacksBaseURL,
	}))
}
