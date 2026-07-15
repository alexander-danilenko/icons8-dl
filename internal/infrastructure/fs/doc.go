// Package fs adapts the local filesystem for downloads.
//
// Layer role: infrastructure (outbound adapter). It depends on the standard
// library, and on the application layer only for the compile-time assertion that
// Workspace satisfies the application.Workspace port.
package fs
