package session

import (
	"os"
	"path/filepath"
	"strings"
)

// NormalizeWorkspace canonicalizes a workspace path by expanding a leading "~" / "~/",
// resolving absolute paths, best-effort evaluating symlinks, and cleaning the result.
// An empty or whitespace-only input returns "".
func NormalizeWorkspace(path string) string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return ""
	}

	if trimmed == "~" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			trimmed = home
		}
	} else if strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, "~\\") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			trimmed = filepath.Join(home, trimmed[2:])
		}
	}

	if abs, err := filepath.Abs(trimmed); err == nil {
		trimmed = abs
	}
	if eval, err := filepath.EvalSymlinks(trimmed); err == nil {
		trimmed = eval
	}
	return filepath.Clean(trimmed)
}

// SameWorkspace reports whether a and b resolve to the same non-empty canonical workspace path.
func SameWorkspace(a, b string) bool {
	na := NormalizeWorkspace(a)
	nb := NormalizeWorkspace(b)
	return na != "" && nb != "" && na == nb
}
