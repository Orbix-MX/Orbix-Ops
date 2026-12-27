package core

import (
	"fmt"
	"path"
	"strings"
)

const (
	maxWatchPaths       = 50
	maxWatchPathPattern = 256
)

// NormalizeWatchPaths validates and canonicalizes webhook watch path patterns.
//
// Supported pattern forms (repo-relative, forward slashes):
//   - "dir/**" or "dir/": any file under dir (recursive).
//   - "file.json", "dir/*.ts": path.Match glob against the full path ('*' does not cross '/').
//
// Duplicates and blank entries are dropped. A nil/empty result disables path filtering.
func NormalizeWatchPaths(patterns []string) ([]string, error) {
	out := make([]string, 0, len(patterns))
	seen := make(map[string]struct{}, len(patterns))
	for _, raw := range patterns {
		p := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
		p = strings.TrimPrefix(p, "./")
		p = strings.TrimLeft(p, "/")
		if p == "" {
			continue
		}
		if len(p) > maxWatchPathPattern {
			return nil, NewValidationError("watch_paths", fmt.Sprintf("pattern %q exceeds %d characters", raw, maxWatchPathPattern))
		}
		if strings.HasSuffix(p, "/") {
			p += "**"
		}
		for _, seg := range strings.Split(p, "/") {
			if seg == ".." {
				return nil, NewValidationError("watch_paths", fmt.Sprintf("pattern %q must not contain '..'", raw))
			}
		}
		if body, ok := strings.CutSuffix(p, "/**"); ok {
			if strings.Contains(body, "**") {
				return nil, NewValidationError("watch_paths", fmt.Sprintf("pattern %q: '**' is only supported as a trailing '/**'", raw))
			}
		} else if p == "**" {
			// Matches everything; equivalent to no filter.
		} else if strings.Contains(p, "**") {
			return nil, NewValidationError("watch_paths", fmt.Sprintf("pattern %q: '**' is only supported as a trailing '/**'", raw))
		}
		if _, err := path.Match(strings.TrimSuffix(p, "/**"), ""); err != nil {
			return nil, NewValidationError("watch_paths", fmt.Sprintf("pattern %q is not a valid glob", raw))
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	if len(out) > maxWatchPaths {
		return nil, NewValidationError("watch_paths", fmt.Sprintf("at most %d patterns are allowed", maxWatchPaths))
	}
	return out, nil
}

// MatchesWatchPaths reports whether any changed file matches any normalized pattern.
// An empty pattern list matches everything (no filter configured).
func MatchesWatchPaths(patterns, changedFiles []string) bool {
	if len(patterns) == 0 {
		return true
	}
	for _, f := range changedFiles {
		f = strings.TrimLeft(strings.ReplaceAll(f, "\\", "/"), "/")
		for _, p := range patterns {
			if matchWatchPath(p, f) {
				return true
			}
		}
	}
	return false
}

func matchWatchPath(pattern, file string) bool {
	if pattern == "**" {
		return true
	}
	if dir, ok := strings.CutSuffix(pattern, "/**"); ok {
		// Match the directory prefix segment-by-segment so globs in the prefix still work.
		dirSegs := strings.Split(dir, "/")
		fileSegs := strings.Split(file, "/")
		if len(fileSegs) <= len(dirSegs) {
			return false
		}
		for i, seg := range dirSegs {
			if ok, _ := path.Match(seg, fileSegs[i]); !ok {
				return false
			}
		}
		return true
	}
	ok, _ := path.Match(pattern, file)
	return ok
}
