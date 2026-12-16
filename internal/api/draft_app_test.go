package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/git"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/process"
	rt "github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime/golang"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime/python"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/secrets"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite"
	"github.com/orbix-deploy/orbix-deploy/internal/api"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
	"github.com/orbix-deploy/orbix-deploy/pkg/client"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

func TestApplicationDraftLifecycleAndDeployValidationGateE2E(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	tmpDir := t.TempDir()
	db, err := sqlite.Open(ctx, filepath.Join(tmpDir, "orbix.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	secretMgr, err := secrets.NewManager(tmpDir)
	if err != nil {
		t.Fatalf("secret manager: %v", err)
	}
	store := sqlite.NewStore(db)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	logMgr := logs.NewManager(filepath.Join(tmpDir, "logs"), 0, 0)
	procMgr := process.NewManager(logMgr, logger)
	defer procMgr.ShutdownAll(context.Background())

	runtimeReg := rt.NewRegistry(python.NewEngine(""), golang.NewEngine())
	appSvc := service.NewApplicationService(store, store, logger)
	sysSvc := service.NewSystemService(store, tmpDir, "127.0.0.1:9090")
	envSvc := service.NewEnvService(appSvc, store, secretMgr, store, logger)
	deploySvc := service.NewDeploymentService(service.DeploymentServiceConfig{
		Apps:        appSvc,
		AppRepo:     store,
		EnvService:  envSvc,
		Repo:        store,
		GitClient:   git.NewClient(),
		Runtimes:    runtimeReg,
		ProcManager: procMgr,
		LogManager:  logMgr,
		Audit:       store,
		ReleasesDir: filepath.Join(tmpDir, "releases"),
		Logger:      logger,
	})

	const adminToken = "draft-test-admin-token"
	adminSrv := httptest.NewServer(api.NewAdminServer(api.AdminServerDeps{
		AdminToken: adminToken,
		Apps:       appSvc,
		System:     sysSvc,
		Env:        envSvc,
		Deploy:     deploySvc,
		Runtimes:   runtimeReg,
		Logs:       logMgr,
		Logger:     logger,
	}).Handler())
	defer adminSrv.Close()

	cli := client.New(adminSrv.URL, adminToken, client.WithClientName("draft-e2e"))

	// 1. Draft with embedded credentials in repo_url must STILL be rejected for security.
	if _, err := cli.CreateApp(ctx, contracts.CreateApplicationRequest{
		Name:    "unsafe-draft",
		RepoURL: "https://token:secret@github.com/org/repo",
		IsDraft: true,
	}); err == nil {
		t.Fatalf("expected draft with embedded credentials to be rejected")
	}

	// 2. Save an incomplete Git draft (no repo_url, invalid health path).
	gitDraft, err := cli.CreateApp(ctx, contracts.CreateApplicationRequest{
		Name:        "wip-git-agent",
		Description: "Work in progress",
		SourceType:  "git",
		HealthCheck: &contracts.HealthCheckDTO{Path: "missing-slash"},
		IsDraft:     true,
	})
	if err != nil {
		t.Fatalf("create git draft: %v", err)
	}
	if !gitDraft.IsDraft || gitDraft.DeployReady || len(gitDraft.ValidationErrors) < 2 {
		t.Fatalf("expected invalid draft with >=2 validation errors, got %+v", gitDraft)
	}

	// 3. Attempting to deploy an invalid draft must return 400 validation_error and create NO deployments.
	if _, err := cli.Deploy(ctx, gitDraft.Name); err == nil {
		t.Fatalf("expected Deploy to reject invalid draft")
	} else {
		var apiErr *client.APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusBadRequest || apiErr.Code != "validation_error" {
			t.Fatalf("expected 400 validation_error on Deploy, got %v", err)
		}
	}
	deps, err := cli.ListDeployments(ctx, gitDraft.Name, 10)
	if err != nil || deps.Total != 0 {
		t.Fatalf("expected 0 deployments created for rejected draft, got %+v err=%v", deps, err)
	}

	// 4. Attempting to start a draft must fail with 409 conflict.
	if _, err := cli.StartApp(ctx, gitDraft.Name); err == nil {
		t.Fatalf("expected StartApp to fail for draft")
	}

	// 5. Attempting to finalize (is_draft=false) while still invalid must fail with 400 validation_error.
	falseVal := false
	if _, err := cli.UpdateApp(ctx, gitDraft.ID, contracts.UpdateApplicationRequest{IsDraft: &falseVal}); err == nil {
		t.Fatalf("expected finalizing incomplete draft to fail validation")
	}

	// 6. Save a local-folder draft pointing to a directory that does NOT exist yet on host.
	missingDir := filepath.Join(t.TempDir(), "not-created-yet")
	localDraft, err := cli.CreateApp(ctx, contracts.CreateApplicationRequest{
		Name:        "wip-local-agent",
		SourceType:  "local",
		LocalPath:   missingDir,
		RuntimeType: "auto",
		IsDraft:     true,
	})
	if err != nil {
		t.Fatalf("create local draft with nonexistent dir: %v", err)
	}
	if !localDraft.IsDraft || localDraft.DeployReady || len(localDraft.ValidationErrors) == 0 {
		t.Fatalf("expected local draft with missing host dir to be not deploy_ready, got %+v", localDraft)
	}
	if _, err := cli.Deploy(ctx, localDraft.Name); err == nil {
		t.Fatalf("expected Deploy to reject local draft whose host directory does not exist")
	}

	// 7. Create the real local Go agent folder and verify the draft becomes deploy_ready automatically.
	if err := os.MkdirAll(missingDir, 0o750); err != nil {
		t.Fatal(err)
	}
	examplesDir := filepath.Join("..", "..", "examples", "go-agent")
	for _, fname := range []string{"go.mod", "main.go", "orbix.yaml"} {
		raw, err := os.ReadFile(filepath.Join(examplesDir, fname))
		if err != nil {
			t.Fatalf("read example %s: %v", fname, err)
		}
		if err := os.WriteFile(filepath.Join(missingDir, fname), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	refreshed, err := cli.GetApp(ctx, localDraft.Name)
	if err != nil {
		t.Fatalf("get local draft after creating dir: %v", err)
	}
	if !refreshed.IsDraft || !refreshed.DeployReady || len(refreshed.ValidationErrors) != 0 {
		t.Fatalf("expected local draft to become deploy_ready once host dir exists, got %+v", refreshed)
	}

	// 8. Configure required secrets on the draft and deploy! Deploy must succeed and clear is_draft=false.
	_, _ = cli.SetEnv(ctx, localDraft.Name, contracts.SetEnvVarRequest{Key: "APP_VERSION", Value: "1.0.0", IsSecret: false})
	_, _ = cli.SetEnv(ctx, localDraft.Name, contracts.SetEnvVarRequest{Key: "AGENT_API_KEY", Value: "sk-draft-secret", IsSecret: true})

	dep, err := cli.Deploy(ctx, localDraft.Name)
	if err != nil || dep.Status != "succeeded" || dep.AssignedPort == 0 {
		t.Fatalf("deploy valid draft failed: %v dep=%+v", err, dep)
	}

	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/version", dep.AssignedPort))
	if err != nil {
		t.Fatalf("GET /version: %v", err)
	}
	var ver map[string]string
	_ = json.NewDecoder(resp.Body).Decode(&ver)
	resp.Body.Close()
	if ver["service"] != "orbix-go-agent" || ver["version"] != "1.0.0" {
		t.Fatalf("unexpected running service version: %+v", ver)
	}

	deployedApp, err := cli.GetApp(ctx, localDraft.Name)
	if err != nil {
		t.Fatalf("get deployed app: %v", err)
	}
	if deployedApp.IsDraft || !deployedApp.DeployReady {
		t.Fatalf("expected deployed draft to clear is_draft=false, got %+v", deployedApp)
	}

	// 9. Already-deployed application cannot be reverted back into a draft.
	trueVal := true
	if _, err := cli.UpdateApp(ctx, deployedApp.ID, contracts.UpdateApplicationRequest{IsDraft: &trueVal}); err == nil {
		t.Fatalf("expected reverting a deployed app back to draft to fail")
	}
}
