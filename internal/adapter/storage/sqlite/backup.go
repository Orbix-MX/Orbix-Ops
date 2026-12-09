package sqlite

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// BackupTo creates an atomic, WAL-consistent online snapshot of the SQLite database
// at destPath using SQLite's native VACUUM INTO statement.
func (s *Store) BackupTo(ctx context.Context, destPath string) (int64, error) {
	if destPath == "" {
		return 0, fmt.Errorf("backup destination path is required")
	}
	absPath, err := filepath.Abs(destPath)
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(absPath), 0o750); err != nil {
		return 0, fmt.Errorf("create backup directory: %w", err)
	}
	// VACUUM INTO requires that the destination file does not already exist.
	if _, err := os.Stat(absPath); err == nil {
		return 0, fmt.Errorf("backup destination already exists: %s", absPath)
	}

	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", absPath); err != nil {
		_ = os.Remove(absPath)
		return 0, fmt.Errorf("sqlite VACUUM INTO %s: %w", absPath, err)
	}
	if err := os.Chmod(absPath, 0o600); err != nil {
		// Best effort on Windows.
		_ = err
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}
