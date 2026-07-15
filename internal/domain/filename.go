package domain

import (
	"fmt"
	"strings"
)

// InvalidFilenameChars are characters not allowed in filenames; each is
// replaced by an underscore.
const InvalidFilenameChars = `<>:"/\|?*`

// SanitizeFilename replaces filesystem-unsafe characters in an icon name.
func SanitizeFilename(name string) string {
	out := name
	for _, ch := range InvalidFilenameChars {
		out = strings.ReplaceAll(out, string(ch), "_")
	}
	return out
}

// SafeStyleDir turns a style pack title or code into a single safe path
// component. It sanitizes filesystem-unsafe characters and neutralizes "." /
// ".." so a user-supplied code can never resolve the download directory outside
// the target directory.
func SafeStyleDir(name string) string {
	s := SanitizeFilename(name)
	if s == "" || s == "." || s == ".." {
		return "_"
	}
	return s
}

// ResolveNames maps each icon's ID to a unique ".png" filename. Names come
// solely from the icon batch: within-batch duplicates receive auto-incrementing
// "(n)" suffixes (compared case-insensitively), and icons are processed in the
// given order, so the assignment is deterministic and stable across runs —
// independent of what is already on disk. That stability lets the caller skip an
// icon whose resolved file already exists (resume) instead of re-downloading it
// under a new suffix. This is a pure rule: it performs no filesystem access.
func ResolveNames(icons []Icon) map[string]string {
	takenSet := make(map[string]bool, len(icons))

	result := make(map[string]string, len(icons))
	counts := make(map[string]int)

	for _, icon := range icons {
		base := SanitizeFilename(icon.Name)
		filename := base + ".png"

		if !takenSet[strings.ToLower(filename)] {
			result[icon.ID] = filename
			takenSet[strings.ToLower(filename)] = true
			continue
		}

		for {
			counts[base]++
			candidate := fmt.Sprintf("%s(%d).png", base, counts[base])
			if !takenSet[strings.ToLower(candidate)] {
				result[icon.ID] = candidate
				takenSet[strings.ToLower(candidate)] = true
				break
			}
		}
	}

	return result
}
