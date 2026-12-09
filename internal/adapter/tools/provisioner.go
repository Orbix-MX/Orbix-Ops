package tools

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	PinnedCaddyVersion       = "2.11.9"
	PinnedCloudflaredVersion = "2026.12.0"
)

type ToolSpec struct {
	Name       string
	Version    string
	URL        string
	SHA256     string
	Format     string // "raw", "zip", "tar.gz"
	BinaryName string // filename inside archive or target name
}

// DefaultCatalog contains verified official GitHub release artifacts and SHA256 checksums.
func DefaultSpec(tool, goos, goarch string) (ToolSpec, error) {
	key := tool + "/" + goos + "/" + goarch
	specs := map[string]ToolSpec{
		"caddy/windows/amd64": {
			Name:       "caddy",
			Version:    PinnedCaddyVersion,
			URL:        "https://github.com/caddyserver/caddy/releases/download/v2.11.9/caddy_2.11.9_windows_amd64.zip",
			SHA256:     "ad93112d335ee687100c4c9f11bced16ca590377976b7fe7883882b9e797e472",
			Format:     "zip",
			BinaryName: "caddy.exe",
		},
		"caddy/linux/amd64": {
			Name:       "caddy",
			Version:    PinnedCaddyVersion,
			URL:        "https://github.com/caddyserver/caddy/releases/download/v2.11.9/caddy_2.11.9_linux_amd64.tar.gz",
			SHA256:     "5b8cb7faf8726a2028ad96a66e54e6e81e8f361bc6175e5d22bbd997cc5177fb",
			Format:     "tar.gz",
			BinaryName: "caddy",
		},
		"caddy/linux/arm64": {
			Name:       "caddy",
			Version:    PinnedCaddyVersion,
			URL:        "https://github.com/caddyserver/caddy/releases/download/v2.11.9/caddy_2.11.9_linux_arm64.tar.gz",
			SHA256:     "5e377cff994fc9362a6fcf695c53f226cfca3a3ef85bd3a3687cf252d6310165",
			Format:     "tar.gz",
			BinaryName: "caddy",
		},
		"cloudflared/windows/amd64": {
			Name:       "cloudflared",
			Version:    PinnedCloudflaredVersion,
			URL:        "https://github.com/cloudflare/cloudflared/releases/download/2026.12.0/cloudflared-windows-amd64.exe",
			SHA256:     "d0e5ea55d46d0d28e5b55029f5a960b08751594634eb75e43652aeeb0082bcba",
			Format:     "raw",
			BinaryName: "cloudflared.exe",
		},
		"cloudflared/linux/amd64": {
			Name:       "cloudflared",
			Version:    PinnedCloudflaredVersion,
			URL:        "https://github.com/cloudflare/cloudflared/releases/download/2026.12.0/cloudflared-linux-amd64",
			SHA256:     "55a73f40dfac9bee4a3bde83d8e8ff9364ba35816c4921adca949dc4fb9ba3ef",
			Format:     "raw",
			BinaryName: "cloudflared",
		},
		"cloudflared/linux/arm64": {
			Name:       "cloudflared",
			Version:    PinnedCloudflaredVersion,
			URL:        "https://github.com/cloudflare/cloudflared/releases/download/2026.12.0/cloudflared-linux-arm64",
			SHA256:     "113022beb797eb4bb1fa4a32f451aac7ea013dbfad1a55ee22b59c424bf2d373",
			Format:     "raw",
			BinaryName: "cloudflared",
		},
	}

	spec, ok := specs[key]
	if !ok {
		return ToolSpec{}, fmt.Errorf("no pinned release spec for %s", key)
	}
	return spec, nil
}

type Provisioner struct {
	binDir     string
	httpClient *http.Client
}

func NewProvisioner(binDir string) *Provisioner {
	return &Provisioner{
		binDir: binDir,
		httpClient: &http.Client{
			Timeout: 5 * time.Minute,
		},
	}
}

// Resolve returns the path to tool if present in managed binDir or host PATH.
func (p *Provisioner) Resolve(tool string) (string, bool) {
	binName := tool
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	if p.binDir != "" {
		managed := filepath.Join(p.binDir, binName)
		if info, err := os.Stat(managed); err == nil && !info.IsDir() {
			return managed, true
		}
	}
	if path, err := exec.LookPath(tool); err == nil {
		return path, true
	}
	return "", false
}

// Ensure resolves an existing binary or downloads and SHA256-verifies the pinned release.
func (p *Provisioner) Ensure(ctx context.Context, tool string) (string, error) {
	if existing, ok := p.Resolve(tool); ok {
		return existing, nil
	}
	spec, err := DefaultSpec(tool, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}
	return p.InstallSpec(ctx, spec)
}

// InstallSpec downloads, verifies SHA256, extracts, and atomically installs a tool spec into binDir.
func (p *Provisioner) InstallSpec(ctx context.Context, spec ToolSpec) (string, error) {
	if p.binDir == "" {
		return "", fmt.Errorf("managed bin directory is required")
	}
	if err := os.MkdirAll(p.binDir, 0o750); err != nil {
		return "", fmt.Errorf("create bin dir: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, spec.URL, nil)
	if err != nil {
		return "", fmt.Errorf("create download request: %w", err)
	}
	req.Header.Set("User-Agent", "orbix-deploy")

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("download %s (%s): %w", spec.Name, spec.URL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download %s failed with HTTP %d", spec.Name, resp.StatusCode)
	}

	tmpDownload, err := os.CreateTemp(p.binDir, spec.Name+"-dl-*")
	if err != nil {
		return "", fmt.Errorf("create temp download file: %w", err)
	}
	dlPath := tmpDownload.Name()
	defer os.Remove(dlPath)

	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmpDownload, hasher), resp.Body); err != nil {
		_ = tmpDownload.Close()
		return "", fmt.Errorf("save download %s: %w", spec.Name, err)
	}
	if err := tmpDownload.Close(); err != nil {
		return "", err
	}

	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(actualSHA, spec.SHA256) {
		return "", fmt.Errorf("sha256 mismatch for %s: expected %s, got %s", spec.Name, spec.SHA256, actualSHA)
	}

	targetPath := filepath.Join(p.binDir, spec.BinaryName)
	stagingPath := targetPath + ".tmp"
	defer os.Remove(stagingPath)

	switch spec.Format {
	case "raw":
		if err := copyFile(dlPath, stagingPath, 0o755); err != nil {
			return "", err
		}
	case "zip":
		if err := extractFromZip(dlPath, spec.BinaryName, stagingPath); err != nil {
			return "", err
		}
	case "tar.gz":
		if err := extractFromTarGz(dlPath, spec.BinaryName, stagingPath); err != nil {
			return "", err
		}
	default:
		return "", fmt.Errorf("unsupported archive format %q", spec.Format)
	}

	if err := os.Chmod(stagingPath, 0o755); err != nil {
		return "", err
	}
	_ = os.Remove(targetPath)
	if err := os.Rename(stagingPath, targetPath); err != nil {
		return "", fmt.Errorf("install binary to %s: %w", targetPath, err)
	}
	return targetPath, nil
}

func extractFromZip(zipPath, targetName, destPath string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("open zip: %w", err)
	}
	defer zr.Close()

	for _, f := range zr.File {
		if filepath.Base(f.Name) == targetName {
			rc, err := f.Open()
			if err != nil {
				return err
			}
			defer rc.Close()
			out, err := os.OpenFile(destPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(out, rc)
			closeErr := out.Close()
			if copyErr != nil {
				return copyErr
			}
			return closeErr
		}
	}
	return fmt.Errorf("binary %q not found inside zip archive", targetName)
}

func extractFromTarGz(tgzPath, targetName, destPath string) error {
	f, err := os.Open(tgzPath)
	if err != nil {
		return err
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("open gzip: %w", err)
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read tar: %w", err)
		}
		if filepath.Base(hdr.Name) == targetName {
			out, err := os.OpenFile(destPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(out, tr)
			closeErr := out.Close()
			if copyErr != nil {
				return copyErr
			}
			return closeErr
		}
	}
	return fmt.Errorf("binary %q not found inside tar.gz archive", targetName)
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}
