package updater

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

func buildTestZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func buildTestTarGz(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)
	for name, content := range files {
		hdr := &tar.Header{
			Name: name,
			Mode: 0o755,
			Size: int64(len(content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("tar header %s: %v", name, err)
		}
		if _, err := tw.Write(content); err != nil {
			t.Fatalf("tar write %s: %v", name, err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar close: %v", err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return buf.Bytes()
}

func sha256Of(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestGitHubClientFetchDownloadStageAndApplyZip(t *testing.T) {
	zipBytes := buildTestZip(t, map[string][]byte{
		"orbixd.exe":        []byte("MZ-new-orbixd-0.2.0"),
		"orbix.exe":         []byte("MZ-new-orbix-0.2.0"),
		"orbix-desktop.exe": []byte("MZ-new-desktop-0.2.0"),
		"README.txt":        []byte("ignored non-allowlisted file"),
	})
	assetName := "orbix-deploy-0.2.0-windows-amd64.zip"
	expectedSHA := sha256Of(zipBytes)

	var seenAuthOnCDN string
	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuthOnCDN = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(zipBytes)
	}))
	defer cdnSrv.Close()

	var apiSrv *httptest.Server
	apiSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/Orbix-MX/Orbix-Ops/releases/latest":
			_ = json.NewEncoder(w).Encode(ghRelease{
				TagName:     "v0.2.0",
				Name:        "Release v0.2.0",
				Body:        "Includes auto-update support",
				HTMLURL:     "https://github.com/Orbix-MX/Orbix-Ops/releases/tag/v0.2.0",
				PublishedAt: time.Now().UTC(),
				Assets: []ghAsset{
					{
						ID:                 1,
						Name:               assetName,
						Size:               int64(len(zipBytes)),
						URL:                apiSrv.URL + "/releases/assets/1",
						BrowserDownloadURL: cdnSrv.URL + "/" + assetName,
					},
					{
						ID:                 2,
						Name:               core.SHA256SumsAssetName,
						Size:               128,
						URL:                apiSrv.URL + "/releases/assets/2",
						BrowserDownloadURL: apiSrv.URL + "/download/SHA256SUMS.txt",
					},
				},
			})
		case "/releases/assets/1":
			if r.Header.Get("Authorization") != "Bearer secret-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			http.Redirect(w, r, cdnSrv.URL+"/"+assetName, http.StatusFound)
		case "/releases/assets/2", "/download/SHA256SUMS.txt":
			_, _ = w.Write([]byte(expectedSHA + "  " + assetName + "\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer apiSrv.Close()

	client := NewGitHubClient(
		WithBaseURL(apiSrv.URL),
		WithPlatform("windows", "amd64"),
	)

	ctx := context.Background()
	rel, err := client.FetchRelease(ctx, "Orbix-MX/Orbix-Ops", core.UpdateChannelStable, "", "secret-token")
	if err != nil {
		t.Fatalf("FetchRelease failed: %v", err)
	}
	if rel.Version != "0.2.0" || rel.ExpectedSHA256 != expectedSHA {
		t.Fatalf("unexpected release info: %+v", rel)
	}

	updatesDir := t.TempDir()
	archivePath, actualSHA, err := client.DownloadVerified(ctx, rel, filepath.Join(updatesDir, "downloads"), "secret-token")
	if err != nil {
		t.Fatalf("DownloadVerified failed: %v", err)
	}
	if actualSHA != expectedSHA {
		t.Fatalf("sha mismatch: got %s, want %s", actualSHA, expectedSHA)
	}
	if seenAuthOnCDN != "" {
		t.Fatalf("Authorization header leaked across host redirect to CDN: %q", seenAuthOnCDN)
	}

	stagedDir, manifest, err := StageVerifiedArchive(archivePath, updatesDir, rel.Version, actualSHA)
	if err != nil {
		t.Fatalf("StageVerifiedArchive failed: %v", err)
	}
	if len(manifest.Binaries) != 3 {
		t.Fatalf("expected 3 staged binaries, got %v", manifest.Binaries)
	}
	if _, err := os.Stat(filepath.Join(stagedDir, "README.txt")); !os.IsNotExist(err) {
		t.Fatalf("non-allowlisted file README.txt should not have been extracted")
	}

	// Simulate an existing install directory with older binaries.
	installDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(installDir, "orbixd.exe"), []byte("old-orbixd"), 0o755)
	_ = os.WriteFile(filepath.Join(installDir, "orbix.exe"), []byte("old-orbix"), 0o755)
	_ = os.WriteFile(filepath.Join(installDir, "orbix-desktop.exe"), []byte("old-desktop"), 0o755)

	restartCalled := false
	applier := NewApplier(
		WithTargetDir(installDir),
		WithSkipValidation(true),
		WithRestartFunc(func() error {
			restartCalled = true
			return nil
		}),
	)

	res, err := applier.ApplyStaged(ctx, stagedDir, ApplyOptions{Restart: true})
	if err != nil {
		t.Fatalf("ApplyStaged failed: %v", err)
	}
	if res.ApplyMode != core.UpdateApplyInPlace || !res.RestartIssued || !restartCalled {
		t.Fatalf("unexpected apply result: %+v (restartCalled=%v)", res, restartCalled)
	}

	got, _ := os.ReadFile(filepath.Join(installDir, "orbixd.exe"))
	if string(got) != "MZ-new-orbixd-0.2.0" {
		t.Fatalf("orbixd.exe content = %q", string(got))
	}
	gotDesktop, _ := os.ReadFile(filepath.Join(installDir, "orbix-desktop.exe"))
	if string(gotDesktop) != "MZ-new-desktop-0.2.0" {
		t.Fatalf("orbix-desktop.exe content = %q", string(gotDesktop))
	}
}

func TestDownloadRejectsSHA256Mismatch(t *testing.T) {
	zipBytes := buildTestZip(t, map[string][]byte{"orbixd.exe": []byte("tampered")})
	assetName := "orbix-deploy-0.2.0-windows-amd64.zip"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(zipBytes)
	}))
	defer srv.Close()

	client := NewGitHubClient(WithBaseURL(srv.URL), WithPlatform("windows", "amd64"))
	rel := core.ReleaseInfo{
		Version:        "0.2.0",
		AssetName:      assetName,
		AssetURL:       srv.URL + "/" + assetName,
		ExpectedSHA256: strings.Repeat("a", 64),
	}

	dlDir := t.TempDir()
	_, _, err := client.DownloadVerified(context.Background(), rel, dlDir, "")
	if err == nil || !strings.Contains(err.Error(), "sha256 verification failed") {
		t.Fatalf("expected sha256 verification error, got %v", err)
	}
	entries, _ := os.ReadDir(dlDir)
	if len(entries) != 0 {
		t.Fatalf("expected failed download temp file to be removed, found %d entries", len(entries))
	}
}

func TestStageTarGzIncludesNginxBridgeFiles(t *testing.T) {
	root := "orbix-deploy-0.4.0-linux-amd64/"
	tgzBytes := buildTestTarGz(t, map[string][]byte{
		root + "orbixd":                                  []byte("elf-orbixd"),
		root + "orbix":                                   []byte("elf-orbix"),
		root + "install.sh":                              []byte("#!/usr/bin/env bash\n"),
		root + "setup-nginx-bridge.sh":                   []byte("#!/usr/bin/env bash\n"),
		root + "nginx-bridge/orbix-nginx-reload":         []byte("#!/usr/bin/env python3\n"),
		root + "nginx-bridge/orbix-nginx-reload.path":    []byte("[Path]\n"),
		root + "nginx-bridge/orbix-nginx-reload.service": []byte("[Service]\n"),
		root + "nginx-bridge/tests/test_helper.py":       []byte("import unittest\n"),
	})

	updatesDir := t.TempDir()
	archivePath := filepath.Join(updatesDir, "orbix-deploy-0.4.0-linux-amd64.tar.gz")
	if err := os.WriteFile(archivePath, tgzBytes, 0o640); err != nil {
		t.Fatal(err)
	}

	stagedDir, manifest, err := StageVerifiedArchive(archivePath, updatesDir, "0.4.0", sha256Of(tgzBytes))
	if err != nil {
		t.Fatalf("StageVerifiedArchive: %v", err)
	}
	if len(manifest.Binaries) != 2 {
		t.Fatalf("bridge files must not count as binaries, got %v", manifest.Binaries)
	}
	for _, name := range []string{"setup-nginx-bridge.sh", "orbix-nginx-reload", "orbix-nginx-reload.path", "orbix-nginx-reload.service"} {
		if _, err := os.Stat(filepath.Join(stagedDir, name)); err != nil {
			t.Errorf("expected %s staged flat next to install.sh: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(stagedDir, "test_helper.py")); !os.IsNotExist(err) {
		t.Errorf("helper tests must not be staged, stat err=%v", err)
	}
	if runtime.GOOS != "windows" {
		for name, want := range map[string]os.FileMode{"setup-nginx-bridge.sh": 0o755, "orbix-nginx-reload": 0o755, "orbix-nginx-reload.path": 0o644} {
			info, err := os.Stat(filepath.Join(stagedDir, name))
			if err != nil {
				t.Fatal(err)
			}
			if got := info.Mode().Perm(); got != want {
				t.Errorf("%s mode = %o, want %o", name, got, want)
			}
		}
	}
}

func TestStageTarGzAndProtectedManualMode(t *testing.T) {
	tgzBytes := buildTestTarGz(t, map[string][]byte{
		"orbix-deploy-0.3.0-linux-amd64/orbixd":         []byte("elf-orbixd"),
		"orbix-deploy-0.3.0-linux-amd64/orbix":          []byte("elf-orbix"),
		"orbix-deploy-0.3.0-linux-amd64/install.sh":     []byte("#!/usr/bin/env bash\necho ok\n"),
		"orbix-deploy-0.3.0-linux-amd64/orbixd.service": []byte("[Unit]\nDescription=Orbix\n"),
	})

	updatesDir := t.TempDir()
	archivePath := filepath.Join(updatesDir, "orbix-deploy-0.3.0-linux-amd64.tar.gz")
	if err := os.WriteFile(archivePath, tgzBytes, 0o640); err != nil {
		t.Fatal(err)
	}

	stagedDir, manifest, err := StageVerifiedArchive(archivePath, updatesDir, "0.3.0", sha256Of(tgzBytes))
	if err != nil {
		t.Fatalf("StageVerifiedArchive tar.gz failed: %v", err)
	}
	if len(manifest.Binaries) != 2 {
		t.Fatalf("expected 2 linux binaries, got %v", manifest.Binaries)
	}

	applier := NewApplier(WithTargetDir(t.TempDir()), WithForceProtected(true))
	target := applier.InspectTarget()
	if target.CanSelfApply || target.ApplyMode != core.UpdateApplyStagedManual {
		t.Fatalf("expected staged_manual for protected dir, got %+v", target)
	}

	res, err := applier.ApplyStaged(context.Background(), stagedDir, ApplyOptions{Restart: true})
	if err != nil {
		t.Fatalf("ApplyStaged protected mode failed: %v", err)
	}
	if res.ApplyMode != core.UpdateApplyStagedManual || res.ManualCommand == "" {
		t.Fatalf("expected manual command in protected mode, got %+v", res)
	}
}

func TestStageRejectsZipSlip(t *testing.T) {
	evilZip := buildTestZip(t, map[string][]byte{
		"../../evil.exe": []byte("pwned"),
	})
	updatesDir := t.TempDir()
	archivePath := filepath.Join(updatesDir, "orbix-deploy-0.2.0-windows-amd64.zip")
	if err := os.WriteFile(archivePath, evilZip, 0o640); err != nil {
		t.Fatal(err)
	}
	_, _, err := StageVerifiedArchive(archivePath, updatesDir, "0.2.0", sha256Of(evilZip))
	if err == nil || !strings.Contains(err.Error(), "traversal") {
		t.Fatalf("expected path traversal rejection, got %v", err)
	}
}
