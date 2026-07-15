// Package cli parses command-line arguments, dispatches commands, and wires the
// infrastructure adapters into the application use-cases.
//
// Layer role: infrastructure (inbound adapter and composition entry). It parses
// flags once, up front, so --no-cache and --verbose apply to every command; it
// then constructs the api, fs, and render adapters and drives the application
// use-cases. It depends on application, domain, and its sibling adapters.
package cli
