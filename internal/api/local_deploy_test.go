package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/git"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/process"
	rt "github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime/golang"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime/node"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime/python"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/secrets"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite"
	"github.com/orbix-deploy/orbix-deploy/internal/api"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
	"github.com/orbix-deploy/orbix-deploy/pkg/client"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

func TestLocalFolderDeployOmitsGitHubAzureAndSupportsRollbackE2E(t *testing.T) {
	testLocalDeploy(t, "go-agent", "auto", []string{"go.mod", "main.go", "orbix.yaml"})
}

func TestNodeDeployE2E(t *testing.T) {
	for _, tool := range []string{"node", "npm"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	t.Setenv("npm_config_offline", "true")
	testLocalDeploy(t, "node-agent", "node", []string{"package.json", "package-lock.json", "build.js", "server.js"})
}

func testLocalDeploy(t *testing.T, example, runtimeType string, files []string) {
	t.Helper()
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

	runtimeReg := rt.NewRegistry(python.NewEngine(""), golang.NewEngine(), node.NewEngine())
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
	jobWorker := service.NewJobWorker(store, deploySvc, logger)
	jobWorker.Start(ctx)
	defer jobWorker.Stop()

	webhookSvc := service.NewWebhookService(service.WebhookServiceConfig{
		Apps:       appSvc,
		AppRepo:    store,
		EnvService: envSvc,
		Repo:       store,
		Worker:     jobWorker,
		Audit:      store,
		Logger:     logger,
	})

	const adminToken = "local-deploy-admin-token"
	adminSrv := httptest.NewServer(api.NewAdminServer(api.AdminServerDeps{
		AdminToken: adminToken,
		Apps:       appSvc,
		System:     sysSvc,
		Env:        envSvc,
		Deploy:     deploySvc,
		Webhooks:   webhookSvc,
		Runtimes:   runtimeReg,
		Logs:       logMgr,
		Logger:     logger,
	}).Handler())
	defer adminSrv.Close()

	webhookSrv := httptest.NewServer(api.NewWebhookServer(webhookSvc, logger).Handler())
	defer webhookSrv.Close()

	cli := client.New(adminSrv.URL, adminToken, client.WithClientName("local-e2e"))

	// 1. Prepare a plain local directory (NO git repository, NO remote) using the selected example.
	localAppDir := filepath.Join(t.TempDir(), "my local "+example)
	if err := os.MkdirAll(localAppDir, 0o750); err != nil {
		t.Fatal(err)
	}
	examplesDir := filepath.Join("..", "..", "examples", example)
	for _, fname := range files {
		raw, err := os.ReadFile(filepath.Join(examplesDir, fname))
		if err != nil {
			t.Fatalf("read example %s: %v", fname, err)
		}
		if err := os.WriteFile(filepath.Join(localAppDir, fname), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// 2. Reject creating a local app with auto_deploy=true or missing directory.
	if _, err := cli.CreateApp(ctx, contracts.CreateApplicationRequest{
		Name:       "bad-local-auto",
		SourceType: "local",
		LocalPath:  localAppDir,
		AutoDeploy: true,
	}); err == nil {
		t.Fatalf("expected error when auto_deploy=true on local app")
	}
	if _, err := cli.CreateApp(ctx, contracts.CreateApplicationRequest{
		Name:       "bad-local-missing",
		SourceType: "local",
		LocalPath:  filepath.Join(t.TempDir(), "nonexistent-dir"),
	}); err == nil {
		t.Fatalf("expected error when local_path does not exist")
	}

	// 3. Create local application (inferring source_type="local" from local_path).
	app, err := cli.CreateApp(ctx, contracts.CreateApplicationRequest{
		Name:        "local-" + example,
		LocalPath:   localAppDir,
		RuntimeType: runtimeType,
	})
	if err != nil {
		t.Fatalf("create local app: %v", err)
	}
	if app.SourceType != "local" || app.LocalPath != filepath.Clean(localAppDir) || app.RepoURL != "" || app.Branch != "" || app.AutoDeploy {
		t.Fatalf("unexpected local app fields: %+v", app)
	}

	// 4. Verify GitHub / Azure features are rejected/disabled for local apps.
	if _, err := cli.SetAppGitToken(ctx, app.Name, "ghp_should_be_rejected"); err == nil {
		t.Fatalf("expected SetAppGitToken to fail for local app")
	} else {
		var apiErr *client.APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 validation error for SetAppGitToken, got %v", err)
		}
	}
	if _, err := cli.ConfigureWebhook(ctx, app.Name, contracts.ConfigureWebhookRequest{AutoDeploy: true}); err == nil {
		t.Fatalf("expected ConfigureWebhook to fail for local app")
	}
	// Public GitHub and Azure webhook endpoints must reject deliveries for local apps.
	for _, endpoint := range []string{"/webhooks/github/" + app.ID, "/webhooks/azure/" + app.ID} {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, webhookSrv.URL+endpoint, bytes.NewReader([]byte(`{}`)))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("post %s: %v", endpoint, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401 on %s for local app, got %d", endpoint, resp.StatusCode)
		}
	}

	// 5. Configure required env/secrets and deploy v1 from local folder!
	_, _ = cli.SetEnv(ctx, app.Name, contracts.SetEnvVarRequest{Key: "APP_VERSION", Value: "1.0.0", IsSecret: false})
	_, _ = cli.SetEnv(ctx, app.Name, contracts.SetEnvVarRequest{Key: "AGENT_API_KEY", Value: "sk-local-secret", IsSecret: true})

	dep1, err := cli.Deploy(ctx, app.Name)
	if err != nil || dep1.Status != "succeeded" || dep1.AssignedPort == 0 {
		t.Fatalf("local deploy v1 failed: %v dep=%+v", err, dep1)
	}
	if dep1.CommitSHA == "" || !strings.Contains(dep1.CommitMessage, "Local folder snapshot") {
		t.Fatalf("expected local snapshot metadata on deployment, got sha=%q msg=%q", dep1.CommitSHA, dep1.CommitMessage)
	}
	if dep1.ReleaseDir == localAppDir {
		t.Fatalf("expected immutable release dir separate from source localAppDir")
	}

	checkVersion := func(port int, want string) {
		t.Helper()
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/version", port))
		if err != nil {
			t.Fatalf("GET /version on %d: %v", port, err)
		}
		defer resp.Body.Close()
		var v map[string]string
		_ = json.NewDecoder(resp.Body).Decode(&v)
		if v["service"] != "orbix-"+example || v["version"] != want {
			t.Fatalf("expected orbix-%s %s, got %+v", example, want, v)
		}
	}
	checkVersion(dep1.AssignedPort, "1.0.0")

	// 6. Modify a file in the local folder, bump version, re-deploy -> new snapshot hash + blue-green promotion.
	if err := os.WriteFile(filepath.Join(localAppDir, "VERSION.txt"), []byte("2.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _ = cli.SetEnv(ctx, app.Name, contracts.SetEnvVarRequest{Key: "APP_VERSION", Value: "2.0.0", IsSecret: false})
	dep2, err := cli.Deploy(ctx, app.Name)
	if err != nil || dep2.Status != "succeeded" {
		t.Fatalf("local deploy v2 failed: %v dep=%+v", err, dep2)
	}
	if dep2.CommitSHA == dep1.CommitSHA {
		t.Fatalf("expected new snapshot fingerprint after modifying local folder, got %q", dep2.CommitSHA)
	}
	checkVersion(dep2.AssignedPort, "2.0.0")

	// 7. Roll back to release #1 cleanly.
	_, _ = cli.SetEnv(ctx, app.Name, contracts.SetEnvVarRequest{Key: "APP_VERSION", Value: "1.0.0", IsSecret: false})
	rb, err := cli.Rollback(ctx, app.Name, "")
	if err != nil || rb.Status != "succeeded" || rb.TriggerType != "rollback" {
		t.Fatalf("local rollback failed: %v rb=%+v", err, rb)
	}
	checkVersion(rb.AssignedPort, "1.0.0")
	if runtimeType != "node" {
		return
	}
	if _, err := os.Stat(filepath.Join(localAppDir, "version.json")); !os.IsNotExist(err) {
		t.Fatal("build touched source")
	}
	root := t.TempDir()
	runGitCmd(t, localAppDir, "init", "-b", "main")
	runGitCmd(t, localAppDir, "add", ".")
	runGitCmd(t, localAppDir, "-c", "user.name=Orbix", "-c", "user.email=test@orbix.local", "commit", "-m", "fixture")
	bare := filepath.Join(root, "node.git")
	runGitCmd(t, root, "clone", "--bare", localAppDir, bare)
	runGitCmd(t, bare, "update-server-info")
	gitSrv := httptest.NewServer(http.FileServer(http.Dir(root)))
	defer gitSrv.Close()
	gitApp, err := cli.CreateApp(ctx, contracts.CreateApplicationRequest{Name: "node-git", RepoURL: gitSrv.URL + "/node.git", Branch: "main", RuntimeType: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	dep, err := cli.Deploy(ctx, gitApp.Name)
	if err != nil || dep.Status != "succeeded" {
		t.Fatalf("git node: %+v %v", dep, err)
	}
	checkVersion(dep.AssignedPort, "1.0.0")
	if err := os.WriteFile(filepath.Join(localAppDir, "build.js"), []byte("process.exit(1)"), 0644); err != nil {
		t.Fatal(err)
	}
	if failed, err := cli.Deploy(ctx, app.Name); err == nil && failed.Status != "failed" {
		t.Fatal("expected build failure")
	}
	checkVersion(rb.AssignedPort, "1.0.0")
}
