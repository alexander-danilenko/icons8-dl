// Package application holds the use-cases (Assemble, DownloadQueue, List,
// Search) and the ports they depend on (Catalog, Downloader, Workspace).
//
// Layer role: application. It depends only on the domain layer and on its own
// port interfaces; it never imports infrastructure. Infrastructure adapters
// satisfy the ports implicitly, so the use-cases are driven with fakes in tests
// and real adapters in production. Progress is reported through plain callback
// functions, keeping presentation concerns out of this layer.
package application
