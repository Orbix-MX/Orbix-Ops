package service_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/secrets"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/updater"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
)

type fakeReleaseFetcher struct {
	rel          core.ReleaseInfo
	archiveBytes []byte
	fetchCalls   int
	dlCalls      int
	lastToken    string
}

func (f *fakeReleaseFetcher) FetchRelease(_ context.Context, _ string, _ core.UpdateChannel, _, token string) (core.ReleaseInfo, error) {
	f.fetchCalls++
	f.lastToken = token
	return f.rel, nil
}

func (f *fakeReleaseFetcher) DownloadVerified(_ context.Context, rel core.ReleaseInfo, destDir, token string) (string, string, error) {
	f.dlCalls++
	f.lastToken = token
	if err := os.MkdirAll(destDir, 0o750); err != nil {
		return "", "", err
	}
	p := filepath.Join(destDir, rel.AssetName)
	if err := os.WriteFile(p, f.archiveBytes, 0o640); err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(f.archiveBytes)
	return p, hex.EncodeToString(sum[:]), nil
}

func makeFakeZip(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string][]byte{
		"orbixd.exe": []byte("MZ-new-daemon"),
		"orbix.exe":  []byte("MZ-new-cli"),
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(body)
	}
	_ = zw.Close()
	return buf.Bytes()
}

func TestUpdateServicePolicyPersistenceAndProtectedStage(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	installDir := t.TempDir()

	db, err := sqlite.Open(ctx, filepath.Join(dataDir, "orbix.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	store := sqlite.NewStore(db)
	secMgr, err := secrets.NewManager(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	appSvc := service.NewApplicationService(store, store, nil)
	envSvc := service.NewEnvService(appSvc, store, secMgr, store, nil)

	zipData := makeFakeZip(t)
	sum := sha256.Sum256(zipData)
	fetcher := &fakeReleaseFetcher{
		rel: core.ReleaseInfo{
			TagName:        "v0.5.0",
			Version:        "0.5.0",
			Name:           "v0.5.0",
			PublishedAt:    time.Now().UTC(),
			AssetName:      "orbix-deploy-0.5.0-windows-amd64.zip",
			AssetURL:       "https://example.invalid/orbix.zip",
			AssetSize:      int64(len(zipData)),
			ExpectedSHA256: hex.EncodeToString(sum[:]),
		},
		archiveBytes: zipData,
	}

	svc := service.NewUpdateService(service.UpdateServiceConfig{
		Store:          store,
		Secrets:        envSvc,
		Audit:          store,
		Fetcher:        fetcher,
		Applier:        updater.NewApplier(updater.WithTargetDir(installDir), updater.WithForceProtected(true)),
		DataDir:        dataDir,
		CurrentVersion: "0.1.0",
	})

	// Default policy must be manual + Orbix-MX/Orbix-Ops.
	st := svc.Status(ctx)
	if st.Policy.Repo != core.DefaultUpdateRepo || st.Policy.Mode != core.UpdateModeManualNotify {
		t.Fatalf("unexpected default policy: %+v", st.Policy)
	}
	if st.CanSelfApply || st.ApplyMode != core.UpdateApplyStagedManual {
		t.Fatalf("expected protected staged_manual mode, got %+v", st)
	}

	// Reject invalid repo
	badRepo := "https://github.com/foo/bar"
	if _, err := svc.UpdateConfig(ctx, "test", service.UpdateConfigPatch{Repo: &badRepo}); !errors.Is(err, core.ErrValidation) {
		t.Fatalf("expected ErrValidation for URL repo, got %v", err)
	}

	// Check detects 0.5.0
	st, err = svc.Check(ctx, "test")
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if !st.UpdateAvailable || st.State != core.UpdateStateAvailable {
		t.Fatalf("expected available update, got %+v", st)
	}

	// Apply in protected mode stages and returns manual command without error
	outcome, err := svc.Apply(ctx, "test", service.ApplyUpdateInput{Restart: true})
	if err != nil {
		t.Fatalf("Apply in protected mode failed: %v", err)
	}
	if outcome.ApplyMode != core.UpdateApplyStagedManual || outcome.ManualCommand == "" {
		t.Fatalf("expected staged_manual with manual command, got %+v", outcome)
	}
	if outcome.Status.StagedVersion != "0.5.0" || outcome.Status.StagedDir == "" {
		t.Fatalf("expected staged metadata populated, got %+v", outcome.Status)
	}
}
