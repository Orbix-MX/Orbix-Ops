package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const maxExtractedFileBytes = 256 << 20 // 256 MiB per extracted file

// AllowedReleaseFiles lists the exact artifacts produced by .github/workflows/release.yml.
var AllowedReleaseFiles = map[string]os.FileMode{
	"orbixd":            0o755,
	"orbixd.exe":        0o755,
	"orbix":             0o755,
	"orbix.exe":         0o755,
	"orbix-desktop.exe": 0o755,
	"orbixd.service":    0o644,
	"install.sh":        0o755,
	"uninstall.sh":      0o755,
	// Linux Nginx bridge (staged flat; setup-nginx-bridge.sh falls back to its own
	// directory when nginx-bridge/ is absent). These are never applied as binaries:
	// the operator runs setup-nginx-bridge.sh with sudo.
	"setup-nginx-bridge.sh":      0o755,
	"orbix-nginx-reload":         0o755,
	"orbix-nginx-reload.path":    0o644,
	"orbix-nginx-reload.service": 0o644,
}

type StagedManifest struct {
	Version   string    `json:"version"`
	AssetName string    `json:"asset_name"`
	SHA256    string    `json:"sha256"`
	StagedAt  time.Time `json:"staged_at"`
	Files     []string  `json:"files"`
	Binaries  []string  `json:"binaries"`
}

// StageVerifiedArchive safely extracts an already SHA-256 verified .zip or .tar.gz release archive
// into <updatesDir>/staged/<version>/ atomically and writes manifest.json.
func StageVerifiedArchive(archivePath, updatesDir, version, sha256Hex string) (string, StagedManifest, error) {
	cleanVer := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if cleanVer == "" || strings.Contains(cleanVer, "..") || strings.ContainsAny(cleanVer, `/\`) {
		return "", StagedManifest{}, fmt.Errorf("invalid staging version %q", version)
	}

	stagedRoot := filepath.Join(updatesDir, "staged")
	if err := os.MkdirAll(stagedRoot, 0o750); err != nil {
		return "", StagedManifest{}, fmt.Errorf("create staged root: %w", err)
	}

	tmpDir, err := os.MkdirTemp(stagedRoot, ".extract-"+cleanVer+"-*")
	if err != nil {
		return "", StagedManifest{}, fmt.Errorf("create temp extract dir: %w", err)
	}
	keepTmp := false
	defer func() {
		if !keepTmp {
			_ = os.RemoveAll(tmpDir)
		}
	}()

	var extracted []string
	lower := strings.ToLower(archivePath)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		extracted, err = extractZipArchive(archivePath, tmpDir)
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		extracted, err = extractTarGzArchive(archivePath, tmpDir)
	default:
		return "", StagedManifest{}, fmt.Errorf("unsupported release archive format: %s", filepath.Base(archivePath))
	}
	if err != nil {
		return "", StagedManifest{}, err
	}
	if len(extracted) == 0 {
		return "", StagedManifest{}, fmt.Errorf("release archive %s contained no recognized Orbix binaries", filepath.Base(archivePath))
	}

	sort.Strings(extracted)
	binaries := filterBinaries(extracted)
	if len(binaries) == 0 {
		return "", StagedManifest{}, fmt.Errorf("release archive %s contained no Orbix executables", filepath.Base(archivePath))
	}

	manifest := StagedManifest{
		Version:   cleanVer,
		AssetName: filepath.Base(archivePath),
		SHA256:    strings.ToLower(strings.TrimSpace(sha256Hex)),
		StagedAt:  time.Now().UTC(),
		Files:     extracted,
		Binaries:  binaries,
	}
	rawManifest, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return "", StagedManifest{}, fmt.Errorf("marshal staged manifest: %w", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "manifest.json"), append(rawManifest, '\n'), 0o640); err != nil {
		return "", StagedManifest{}, fmt.Errorf("write staged manifest: %w", err)
	}

	finalDir := filepath.Join(stagedRoot, cleanVer)
	_ = os.RemoveAll(finalDir)
	if err := os.Rename(tmpDir, finalDir); err != nil {
		return "", StagedManifest{}, fmt.Errorf("commit staged directory %s: %w", finalDir, err)
	}
	keepTmp = true
	return finalDir, manifest, nil
}

// ReadStagedManifest loads manifest.json from a staged release directory.
func ReadStagedManifest(stagedDir string) (StagedManifest, error) {
	raw, err := os.ReadFile(filepath.Join(stagedDir, "manifest.json"))
	if err != nil {
		return StagedManifest{}, err
	}
	var m StagedManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return StagedManifest{}, err
	}
	return m, nil
}

func validateArchiveEntryPath(rawName string) (string, error) {
	normalized := strings.ReplaceAll(rawName, "\\", "/")
	if strings.HasPrefix(normalized, "/") || strings.Contains(normalized, ":") {
		return "", fmt.Errorf("unsafe absolute archive path %q", rawName)
	}
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return "", fmt.Errorf("archive path traversal rejected: %q", rawName)
		}
	}
	cleaned := path.Clean(normalized)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("archive path traversal rejected: %q", rawName)
	}
	return path.Base(cleaned), nil
}

func extractZipArchive(zipPath, destDir string) ([]string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("open zip archive: %w", err)
	}
	defer zr.Close()

	seen := make(map[string]struct{})
	var extracted []string

	for _, f := range zr.File {
		baseName, err := validateArchiveEntryPath(f.Name)
		if err != nil {
			return nil, err
		}
		if f.FileInfo().IsDir() {
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("symlinks are forbidden in release archives: %q", f.Name)
		}

		mode, allowed := AllowedReleaseFiles[baseName]
		if !allowed {
			continue
		}
		if _, dup := seen[baseName]; dup {
			return nil, fmt.Errorf("duplicate file %q in release archive", baseName)
		}
		seen[baseName] = struct{}{}

		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("open zip entry %q: %w", f.Name, err)
		}
		target := filepath.Join(destDir, baseName)
		writeErr := writeLimitedFile(target, rc, mode, maxExtractedFileBytes)
		_ = rc.Close()
		if writeErr != nil {
			return nil, fmt.Errorf("extract %q: %w", baseName, writeErr)
		}
		extracted = append(extracted, baseName)
	}

	return extracted, nil
}

func extractTarGzArchive(tgzPath, destDir string) ([]string, error) {
	f, err := os.Open(tgzPath)
	if err != nil {
		return nil, fmt.Errorf("open tar.gz archive: %w", err)
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("open gzip stream: %w", err)
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	seen := make(map[string]struct{})
	var extracted []string

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read tar entry: %w", err)
		}

		baseName, err := validateArchiveEntryPath(hdr.Name)
		if err != nil {
			return nil, err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			continue
		case tar.TypeSymlink, tar.TypeLink:
			return nil, fmt.Errorf("symlinks/hardlinks are forbidden in release archives: %q", hdr.Name)
		case tar.TypeReg:
		default:
			continue
		}

		mode, allowed := AllowedReleaseFiles[baseName]
		if !allowed {
			continue
		}
		if _, dup := seen[baseName]; dup {
			return nil, fmt.Errorf("duplicate file %q in release archive", baseName)
		}
		seen[baseName] = struct{}{}

		target := filepath.Join(destDir, baseName)
		if err := writeLimitedFile(target, tr, mode, maxExtractedFileBytes); err != nil {
			return nil, fmt.Errorf("extract %q: %w", baseName, err)
		}
		extracted = append(extracted, baseName)
	}

	return extracted, nil
}

func writeLimitedFile(destPath string, src io.Reader, mode os.FileMode, maxBytes int64) error {
	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(out, io.LimitReader(src, maxBytes+1))
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(destPath)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(destPath)
		return closeErr
	}
	if n > maxBytes {
		_ = os.Remove(destPath)
		return fmt.Errorf("file exceeds max extracted size (%d bytes)", maxBytes)
	}
	_ = os.Chmod(destPath, mode)
	return nil
}

func filterBinaries(files []string) []string {
	var bins []string
	for _, f := range files {
		switch f {
		case "orbixd", "orbixd.exe", "orbix", "orbix.exe", "orbix-desktop.exe":
			bins = append(bins, f)
		}
	}
	return bins
}
