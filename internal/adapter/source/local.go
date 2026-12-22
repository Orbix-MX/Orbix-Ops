package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// defaultExcludedDirs contains VCS metadata and transient build/venv directories
// that should not be copied into immutable release snapshots.
var defaultExcludedDirs = map[string]bool{
	".git":          true,
	".venv":         true,
	"venv":          true,
	"__pycache__":   true,
	".pytest_cache": true,
	".mypy_cache":   true,
	".ruff_cache":   true,
	".orbix":        true,
}

type CopyRequest struct {
	SkipNodeModules bool
	SourceDir       string
	DestDir         string
	LogWriter       io.Writer
}

type SnapshotInfo struct {
	Fingerprint string // Short deterministic snapshot ID (e.g. "local-a1b2c3d4")
	FileCount   int
	Summary     string
}

// CopyLocalDir creates an immutable snapshot of SourceDir inside DestDir, skipping
// VCS metadata and transient build caches, preventing recursive overlap, and rejecting
// symlinks that escape SourceDir.
func CopyLocalDir(ctx context.Context, req CopyRequest) (SnapshotInfo, error) {
	if strings.TrimSpace(req.SourceDir) == "" {
		return SnapshotInfo{}, fmt.Errorf("local source directory is required")
	}
	if strings.TrimSpace(req.DestDir) == "" {
		return SnapshotInfo{}, fmt.Errorf("destination release directory is required")
	}

	absSrc, err := filepath.Abs(req.SourceDir)
	if err != nil {
		return SnapshotInfo{}, fmt.Errorf("resolve local source path: %w", err)
	}
	absDest, err := filepath.Abs(req.DestDir)
	if err != nil {
		return SnapshotInfo{}, fmt.Errorf("resolve destination release path: %w", err)
	}

	srcInfo, err := os.Stat(absSrc)
	if err != nil {
		return SnapshotInfo{}, fmt.Errorf("local source directory inaccessible (%s): %w", absSrc, err)
	}
	if !srcInfo.IsDir() {
		return SnapshotInfo{}, fmt.Errorf("local source path is not a directory: %s", absSrc)
	}

	// Prevent recursive copying if dest is inside source or source is inside dest.
	if isSubPath(absSrc, absDest) || isSubPath(absDest, absSrc) {
		return SnapshotInfo{}, fmt.Errorf("local source directory (%s) overlaps release directory (%s)", absSrc, absDest)
	}

	if err := os.MkdirAll(absDest, 0o750); err != nil {
		return SnapshotInfo{}, fmt.Errorf("create destination release dir: %w", err)
	}

	if req.LogWriter != nil {
		fmt.Fprintf(req.LogWriter, "[local] copying snapshot from %s\n", absSrc)
	}

	// Collect relative entries deterministically so the content fingerprint is reproducible.
	type fileEntry struct {
		relPath string
		absPath string
		mode    fs.FileMode
	}
	var files []fileEntry
	var skippedSymlinks int

	walkErr := filepath.WalkDir(absSrc, func(current string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if current == absSrc {
			return nil
		}

		name := d.Name()
		if d.IsDir() && (defaultExcludedDirs[name] || (req.SkipNodeModules && name == "node_modules")) {
			return filepath.SkipDir
		}

		rel, err := filepath.Rel(absSrc, current)
		if err != nil {
			return err
		}

		if d.Type()&os.ModeSymlink != 0 {
			resolved, rerr := filepath.EvalSymlinks(current)
			if rerr != nil || !isSubPath(absSrc, resolved) {
				skippedSymlinks++
				return nil
			}
			targetInfo, serr := os.Stat(resolved)
			if serr != nil || targetInfo.IsDir() {
				skippedSymlinks++
				return nil
			}
			files = append(files, fileEntry{
				relPath: rel,
				absPath: resolved,
				mode:    targetInfo.Mode().Perm(),
			})
			return nil
		}

		if d.IsDir() {
			targetDir := filepath.Join(absDest, rel)
			return os.MkdirAll(targetDir, 0o750)
		}

		if !d.Type().IsRegular() {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return err
		}
		files = append(files, fileEntry{
			relPath: rel,
			absPath: current,
			mode:    info.Mode().Perm(),
		})
		return nil
	})
	if walkErr != nil {
		return SnapshotInfo{}, fmt.Errorf("scan local source directory: %w", walkErr)
	}

	sort.Slice(files, func(i, j int) bool {
		return filepath.ToSlash(files[i].relPath) < filepath.ToSlash(files[j].relPath)
	})

	hasher := sha256.New()
	for _, f := range files {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return SnapshotInfo{}, ctxErr
		}
		dstPath := filepath.Join(absDest, f.relPath)
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o750); err != nil {
			return SnapshotInfo{}, fmt.Errorf("create parent dir for %s: %w", f.relPath, err)
		}
		fileHash, err := copyFileAndHash(f.absPath, dstPath, f.mode)
		if err != nil {
			return SnapshotInfo{}, fmt.Errorf("copy %s: %w", f.relPath, err)
		}
		_, _ = io.WriteString(hasher, filepath.ToSlash(f.relPath))
		_, _ = hasher.Write([]byte{0})
		_, _ = hasher.Write(fileHash)
		_, _ = hasher.Write([]byte{'\n'})
	}

	fingerprint := hex.EncodeToString(hasher.Sum(nil))[:12]
	summary := fmt.Sprintf("Local folder snapshot (%d files)", len(files))

	if req.LogWriter != nil {
		fmt.Fprintf(req.LogWriter, "[local] copied %d files (snapshot %s)\n", len(files), fingerprint)
		if skippedSymlinks > 0 {
			fmt.Fprintf(req.LogWriter, "[local] skipped %d external/directory symlinks\n", skippedSymlinks)
		}
	}

	return SnapshotInfo{
		Fingerprint: fingerprint,
		FileCount:   len(files),
		Summary:     summary,
	}, nil
}

func copyFileAndHash(srcPath, dstPath string, perm fs.FileMode) ([]byte, error) {
	in, err := os.Open(srcPath)
	if err != nil {
		return nil, err
	}
	defer in.Close()

	if perm == 0 {
		perm = 0o644
	}
	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return nil, err
	}

	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, h), in); err != nil {
		_ = out.Close()
		return nil, err
	}
	if err := out.Close(); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}

func isSubPath(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}
