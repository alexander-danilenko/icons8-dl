// Package api adapts the Icons8 HTTP endpoints and the on-disk response cache.
//
// Layer role: infrastructure (outbound adapter). It depends on the domain layer
// for entity types and on the application layer only for the compile-time
// assertions that its Catalog and Downloader satisfy the application ports. The
// pagination rules, the literal-comma query encoding, the SHA-256 cache key, and
// the tuned download transport are parity-pinned and live here unchanged.
package api
