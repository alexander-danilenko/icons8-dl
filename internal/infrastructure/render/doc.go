// Package render presents results on the terminal: a download progress bar, an
// indeterminate fetch throbber, and the style-pack / failure tables.
//
// Layer role: infrastructure (inbound adapter). It depends only on the domain
// layer. Both indicators draw solely to an interactive terminal (a
// redirected/piped stream receives nothing), and their UTF-8 glyphs are the only
// non-ASCII output the tool emits.
package render
