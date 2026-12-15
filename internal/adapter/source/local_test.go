package source_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/source"
)

func TestCopyLocalDirCopiesFilesExcludesVCSAndHashesDeterministically(t *testing.T) {
	t.Parallel()

	srcDir := t.TempDir()
	mustWriteFile(t, filepath.Join(srcDir, "main.go"), "package main\nfunc main() {}\n")
	mustWriteFile(t, filepath.Join(srcDir, "sub", "config.yaml"), "version: 1\n")
	// Excluded directories that must NOT be copied into release snapshots.
	mustWriteFile(t, filepath.Join(srcDir, ".git", "HEAD"), "ref: refs/heads/main\n")
	mustWriteFile(t, filepath.Join(srcDir, ".venv", "pyvenv.cfg"), "home = /usr/bin\n")
	mustWriteFile(t, filepath.Join(srcDir, "__pycache__", "mod.pyc"), "bytecode")

	dest1 := filepath.Join(t.TempDir(), "release-1")
	var logBuf bytes.Buffer
	snap1, err := source.CopyLocalDir(context.Background(), source.CopyRequest{
		SourceDir: srcDir,
		DestDir:   dest1,
		LogWriter: &logBuf,
	})
	if err != nil {
		t.Fatalf("CopyLocalDir #1 failed: %v", err)
	}
	if snap1.FileCount != 2 {
		t.Fatalf("expected 2 copied files, got %d (%+v)", snap1.FileCount, snap1)
	}
	if len(snap1.Fingerprint) != 12 {
		t.Fatalf("expected 12-char hex fingerprint, got %q", snap1.Fingerprint)
	}
	if !strings.Contains(logBuf.String(), "copied 2 files") {
		t.Fatalf("expected copy summary in log output, got: %s", logBuf.String())
	}

	// Verify copied files exist and excluded dirs do not.
	if _, err := os.Stat(filepath.Join(dest1, "main.go")); err != nil {
		t.Fatalf("expected main.go copied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest1, "sub", "config.yaml")); err != nil {
		t.Fatalf("expected sub/config.yaml copied: %v", err)
	}
	for _, excluded := range []string{".git", ".venv", "__pycache__"} {
		if _, err := os.Stat(filepath.Join(dest1, excluded)); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be excluded from snapshot", excluded)
		}
	}

	// Second snapshot with identical contents must have identical fingerprint.
	dest2 := filepath.Join(t.TempDir(), "release-2")
	snap2, err := source.CopyLocalDir(context.Background(), source.CopyRequest{
		SourceDir: srcDir,
		DestDir:   dest2,
	})
	if err != nil {
		t.Fatalf("CopyLocalDir #2 failed: %v", err)
	}
	if snap2.Fingerprint != snap1.Fingerprint {
		t.Fatalf("expected deterministic fingerprint %q, got %q", snap1.Fingerprint, snap2.Fingerprint)
	}

	// Modifying a source file must change the snapshot fingerprint.
	mustWriteFile(t, filepath.Join(srcDir, "main.go"), "package main\n// v2\nfunc main() {}\n")
	dest3 := filepath.Join(t.TempDir(), "release-3")
	snap3, err := source.CopyLocalDir(context.Background(), source.CopyRequest{
		SourceDir: srcDir,
		DestDir:   dest3,
	})
	if err != nil {
		t.Fatalf("CopyLocalDir #3 failed: %v", err)
	}
	if snap3.Fingerprint == snap1.Fingerprint {
		t.Fatalf("expected fingerprint to change after file edit, remained %q", snap3.Fingerprint)
	}
}

func TestCopyLocalDirRejectsInvalidAndOverlappingPaths(t *testing.T) {
	t.Parallel()

	srcDir := t.TempDir()
	mustWriteFile(t, filepath.Join(srcDir, "app.py"), "print('hi')\n")

	// Destination inside source must fail to prevent recursive copy.
	if _, err := source.CopyLocalDir(context.Background(), source.CopyRequest{
		SourceDir: srcDir,
		DestDir:   filepath.Join(srcDir, "releases", "r1"),
	}); err == nil {
		t.Fatalf("expected error when dest is inside source")
	}

	// Non-existent source must fail.
	if _, err := source.CopyLocalDir(context.Background(), source.CopyRequest{
		SourceDir: filepath.Join(t.TempDir(), "does-not-exist"),
		DestDir:   filepath.Join(t.TempDir(), "out"),
	}); err == nil {
		t.Fatalf("expected error for missing source dir")
	}

	// File path instead of directory must fail.
	if _, err := source.CopyLocalDir(context.Background(), source.CopyRequest{
		SourceDir: filepath.Join(srcDir, "app.py"),
		DestDir:   filepath.Join(t.TempDir(), "out"),
	}); err == nil {
		t.Fatalf("expected error when source is a regular file")
	}
}

func mustWriteFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatalf("mkdir %s: %v", p, err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
}
