// Command icons8-dl downloads icons from the Icons8 website API.
package main

import "os"

// version is injected at build time via -ldflags "-X main.version=...".
// GoReleaser sets it to the git tag; it defaults to "dev" for local builds.
var version = "dev"

func main() {
	os.Exit(runMain(os.Args[1:], version))
}
