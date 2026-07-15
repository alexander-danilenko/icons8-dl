// Command icons8-dl downloads icons from the Icons8 website API.
//
// main.go is the composition root: it holds the build-time version and the
// production Icons8 endpoints, and hands off to the cli inbound adapter. All
// program logic lives under internal/ in the domain, application, and
// infrastructure layers.
package main

import (
	"os"

	"github.com/alexander-danilenko/icons8-dl/internal/infrastructure/api"
	"github.com/alexander-danilenko/icons8-dl/internal/infrastructure/cli"
)

// version is injected at build time via -ldflags "-X main.version=...".
// GoReleaser sets it to the git tag; it defaults to "dev" for local builds.
var version = "dev"

func main() {
	os.Exit(cli.Main(os.Args[1:], version, os.Stdout, os.Stderr, cli.Endpoints{
		IconsBaseURL:      api.DefaultIconsBaseURL,
		DownloadBaseURL:   api.DefaultDownloadBaseURL,
		StylePacksBaseURL: api.DefaultStylePacksBaseURL,
	}))
}
