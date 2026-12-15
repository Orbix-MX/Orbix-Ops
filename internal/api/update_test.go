package api_test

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

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/secrets"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/updater"
	"github.com/orbix-deploy/orbix-deploy/internal/api"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
	"github.com/orbix-deploy/orbix-deploy/pkg/client"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

func buildPlatformReleaseArchive(t *testing.T, goos string) []byte {
	t.Helper()
	var buf bytes.Buffer
	if goos == "windows" {
		zw := zip.NewWriter(&buf)
		files := map[string][]byte{
			"orbixd.exe":        []byte("MZ-orbixd-0.9.0"),
			"orbix.exe":         []byte("MZ-orbix-0.9.0"),
			"orbix-desktop.exe": []byte("MZ-desktop-0.9.0"),
		}
		for name, content := range files {
			w, err := zw.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write(content); err != nil {
				t.Fatal(err)
			}
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}

	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)
	files := map[string][]byte{
		"orbix-deploy-0.9.0-linux/orbixd":     []byte("elf-orbixd-0.9.0"),
		"orbix-deploy-0.9.0-linux/orbix":      []byte("elf-orbix-0.9.0"),
		"orbix-deploy-0.9.0-linux/install.sh": []byte("#!/usr/bin/env bash\n"),
	}
	for name, content := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSelfUpdateEndToEnd(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	installDir := t.TempDir()

	db, err := sqlite.Open(ctx, filepath.Join(dataDir, "orbix.db"))
	if err != nil {
		t.Fatalf("sqlite.Open: %v", err)
	}
	defer db.Close()

	store := sqlite.NewStore(db)
	secMgr, err := secrets.NewManager(dataDir)
	if err != nil {
		t.Fatalf("secrets.NewManager: %v", err)
	}

	appSvc := service.NewApplicationService(store, store, nil)
	sysSvc := service.NewSystemService(store, dataDir, "127.0.0.1:9090")
	envSvc := service.NewEnvService(appSvc, store, secMgr, store, nil)

	archiveBytes := buildPlatformReleaseArchive(t, runtime.GOOS)
	sum := sha256.Sum256(archiveBytes)
	expectedSHA := hex.EncodeToString(sum[:])

	assetName, err := core.ExpectedReleaseAssetName("0.9.0", runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatalf("ExpectedReleaseAssetName: %v", err)
	}

	// Pre-populate installDir with current binaries.
	if runtime.GOOS == "windows" {
		_ = os.WriteFile(filepath.Join(installDir, "orbixd.exe"), []byte("old-d"), 0o755)
		_ = os.WriteFile(filepath.Join(installDir, "orbix.exe"), []byte("old-cli"), 0o755)
		_ = os.WriteFile(filepath.Join(installDir, "orbix-desktop.exe"), []byte("old-ui"), 0o755)
	} else {
		_ = os.WriteFile(filepath.Join(installDir, "orbixd"), []byte("old-d"), 0o755)
		_ = os.WriteFile(filepath.Join(installDir, "orbix"), []byte("old-cli"), 0o755)
	}

	var seenAuthHeader string
	var ghSrv *httptest.Server
	ghSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuthHeader = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/repos/Orbix-MX/Orbix-Ops/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name":     "v0.9.0",
				"name":         "Orbix Deploy v0.9.0",
				"body":         "Automated self-update release",
				"html_url":     "https://github.com/Orbix-MX/Orbix-Ops/releases/tag/v0.9.0",
				"published_at": time.Now().UTC(),
				"assets": []map[string]any{
					{
						"id":                   10,
						"name":                 assetName,
						"size":                 len(archiveBytes),
						"url":                  ghSrv.URL + "/releases/assets/10",
						"browser_download_url": ghSrv.URL + "/download/" + assetName,
					},
					{
						"id":                   11,
						"name":                 core.SHA256SumsAssetName,
						"size":                 100,
						"url":                  ghSrv.URL + "/releases/assets/11",
						"browser_download_url": ghSrv.URL + "/download/SHA256SUMS.txt",
					},
				},
			})
		case "/releases/assets/11", "/download/SHA256SUMS.txt":
			_, _ = w.Write([]byte(expectedSHA + "  " + assetName + "\n"))
		case "/releases/assets/10", "/download/" + assetName:
			_, _ = w.Write(archiveBytes)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ghSrv.Close()

	restarted := false
	updateSvc := service.NewUpdateService(service.UpdateServiceConfig{
		Store:          store,
		Secrets:        envSvc,
		Audit:          store,
		Fetcher:        updater.NewGitHubClient(updater.WithBaseURL(ghSrv.URL)),
		Applier:        updater.NewApplier(updater.WithTargetDir(installDir), updater.WithSkipValidation(true), updater.WithRestartFunc(func() error { restarted = true; return nil })),
		DataDir:        dataDir,
		CurrentVersion: "0.1.0",
	})

	adminToken := "test-update-admin-token"
	adminSrv := api.NewAdminServer(api.AdminServerDeps{
		AdminToken: adminToken,
		Apps:       appSvc,
		System:     sysSvc,
		Env:        envSvc,
		Updates:    updateSvc,
	})
	httpSrv := httptest.NewServer(adminSrv.Handler())
	defer httpSrv.Close()

	cli := client.New(httpSrv.URL, adminToken, client.WithClientName("test-cli"))

	// 1. Default status
	st, err := cli.UpdateStatus(ctx)
	if err != nil {
		t.Fatalf("UpdateStatus: %v", err)
	}
	if st.Policy.Repo != core.DefaultUpdateRepo || st.Policy.Mode != "manual" || st.TokenConfigured {
		t.Fatalf("unexpected default update status: %+v", st)
	}

	// 2. Configure policy + optional encrypted token
	modeAuto := "auto"
	interval := 3600
	tok := "ghp_test_optional_token_12345"
	st, err = cli.UpdateSelfUpdateConfig(ctx, contracts.UpdateConfigRequest{
		Mode:             &modeAuto,
		CheckIntervalSec: &interval,
		GitHubToken:      &tok,
	})
	if err != nil {
		t.Fatalf("UpdateSelfUpdateConfig: %v", err)
	}
	if st.Policy.Mode != "auto" || !st.TokenConfigured || st.Policy.CheckIntervalSec != 3600 {
		t.Fatalf("unexpected updated status: %+v", st)
	}
	rawJSON, _ := json.Marshal(st)
	if strings.Contains(string(rawJSON), tok) {
		t.Fatal("GitHub token leaked in UpdateStatusDTO response!")
	}

	// 3. Check for updates (sends encrypted token to mock GitHub)
	st, err = cli.CheckForUpdates(ctx)
	if err != nil {
		t.Fatalf("CheckForUpdates: %v", err)
	}
	if !st.UpdateAvailable || st.Latest == nil || st.Latest.Version != "0.9.0" {
		t.Fatalf("expected 0.9.0 update available, got %+v", st)
	}
	if seenAuthHeader != "Bearer "+tok {
		t.Fatalf("expected Bearer token header, got %q", seenAuthHeader)
	}

	// 4. Clear token
	st, err = cli.UpdateSelfUpdateConfig(ctx, contracts.UpdateConfigRequest{ClearToken: true})
	if err != nil {
		t.Fatalf("clear token failed: %v", err)
	}
	if st.TokenConfigured {
		t.Fatal("expected token_configured=false after clear")
	}

	// 5. Apply update (download, verify SHA-256, stage, replace, restart)
	wantRestart := true
	applyRes, err := cli.ApplyUpdate(ctx, contracts.ApplyUpdateRequest{Restart: &wantRestart})
	if err != nil {
		t.Fatalf("ApplyUpdate: %v", err)
	}
	if applyRes.ApplyMode != "in_place" || !applyRes.RestartIssued || !restarted {
		t.Fatalf("unexpected apply response: %+v", applyRes)
	}
	if len(applyRes.ReplacedFiles) < 2 {
		t.Fatalf("expected replaced binaries, got %v", applyRes.ReplacedFiles)
	}

	if runtime.GOOS == "windows" {
		b, _ := os.ReadFile(filepath.Join(installDir, "orbixd.exe"))
		if string(b) != "MZ-orbixd-0.9.0" {
			t.Fatalf("orbixd.exe not updated: %q", string(b))
		}
	} else {
		b, _ := os.ReadFile(filepath.Join(installDir, "orbixd"))
		if string(b) != "elf-orbixd-0.9.0" {
			t.Fatalf("orbixd not updated: %q", string(b))
		}
	}

	// Verify audit trail recorded.
	events, err := store.ListRecentAuditEvents(ctx, 20)
	if err != nil {
		t.Fatalf("ListRecentAuditEvents: %v", err)
	}
	foundApply := false
	for _, ev := range events {
		if ev.Action == "system.update.apply" && ev.Outcome == core.AuditSuccess {
			foundApply = true
		}
	}
	if !foundApply {
		t.Fatalf("expected system.update.apply audit event")
	}
}

func TestSelfUpdateCheckWhenRepoHasNoReleasesYet(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()

	db, err := sqlite.Open(ctx, filepath.Join(dataDir, "orbix.db"))
	if err != nil {
		t.Fatalf("sqlite.Open: %v", err)
	}
	defer db.Close()

	store := sqlite.NewStore(db)
	secMgr, err := secrets.NewManager(dataDir)
	if err != nil {
		t.Fatalf("secrets.NewManager: %v", err)
	}

	appSvc := service.NewApplicationService(store, store, nil)
	sysSvc := service.NewSystemService(store, dataDir, "127.0.0.1:9090")
	envSvc := service.NewEnvService(appSvc, store, secMgr, store, nil)

	// Mimic real GitHub behavior for a public repo with 0 published releases:
	// /releases/latest -> 404, /releases -> 200 [].
	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/Orbix-MX/Orbix-Ops/releases/latest":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		case "/repos/Orbix-MX/Orbix-Ops/releases":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ghSrv.Close()

	updateSvc := service.NewUpdateService(service.UpdateServiceConfig{
		Store:          store,
		Secrets:        envSvc,
		Audit:          store,
		Fetcher:        updater.NewGitHubClient(updater.WithBaseURL(ghSrv.URL)),
		Applier:        updater.NewApplier(updater.WithTargetDir(t.TempDir())),
		DataDir:        dataDir,
		CurrentVersion: "0.1.0-dev",
	})

	const adminToken = "test-empty-releases-token"
	adminSrv := api.NewAdminServer(api.AdminServerDeps{
		AdminToken: adminToken,
		Apps:       appSvc,
		System:     sysSvc,
		Env:        envSvc,
		Updates:    updateSvc,
	})
	httpSrv := httptest.NewServer(adminSrv.Handler())
	defer httpSrv.Close()

	cli := client.New(httpSrv.URL, adminToken, client.WithClientName("test-cli"))
	st, err := cli.CheckForUpdates(ctx)
	if err != nil {
		t.Fatalf("CheckForUpdates should succeed cleanly when repo has 0 releases yet, got: %v", err)
	}
	if st.UpdateAvailable || st.State != string(core.UpdateStateUpToDate) || st.Latest != nil {
		t.Fatalf("expected up_to_date with Latest=nil, got: %+v", st)
	}
	if st.LastCheckedAt == nil {
		t.Fatalf("expected LastCheckedAt to be populated")
	}

	// Apply should still return a clear 404 no_releases error instead of generic "resource not found".
	_, err = cli.ApplyUpdate(ctx, contracts.ApplyUpdateRequest{})
	if err == nil || !strings.Contains(err.Error(), "no published") {
		t.Fatalf("expected descriptive no_releases error on ApplyUpdate, got: %v", err)
	}
}
