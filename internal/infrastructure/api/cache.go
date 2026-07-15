package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
)

// cacheDirName is the cache subdirectory created inside the system temp dir.
const cacheDirName = "icons8"

// cacheDir is the on-disk cache root: <system-temp>/icons8.
func cacheDir() string {
	return filepath.Join(os.TempDir(), cacheDirName)
}

// cachePath returns the on-disk path of the cache entry for url, keyed by the
// hex SHA-256 of the full request URL.
func cachePath(rawURL string) string {
	sum := sha256.Sum256([]byte(rawURL))
	return filepath.Join(cacheDir(), hex.EncodeToString(sum[:])+".json")
}

// cacheRead returns the cached response bytes for url and true on a cache hit. A
// missing file or a corrupt (non-JSON) entry is reported as a miss so the caller
// re-fetches instead of erroring.
func cacheRead(rawURL string) ([]byte, bool) {
	data, err := os.ReadFile(cachePath(rawURL))
	if err != nil {
		return nil, false
	}
	if !json.Valid(data) {
		return nil, false
	}
	return data, true
}

// cacheWrite stores body as pretty-printed JSON for url. Any error is returned
// so the caller can log it; caching failures are never fatal to a run.
func cacheWrite(rawURL string, body []byte) error {
	if err := os.MkdirAll(cacheDir(), 0o755); err != nil {
		return err
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, body, "", "  "); err != nil {
		return err
	}
	return os.WriteFile(cachePath(rawURL), pretty.Bytes(), 0o644)
}
