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
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/git"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/process"
	rt "github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime/python"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/secrets"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite"
	"github.com/orbix-deploy/orbix-deploy/internal/api"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
	"github.com/orbix-deploy/orbix-deploy/pkg/client"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

func setupTestServer(t *testing.T, token string) (*httptest.Server, *sqlite.Store, *process.Manager) {
	t.Helper()
	ctx := context.Background()
	tmpDir := t.TempDir()
	db, err := sqlite.Open(ctx, filepath.Join(tmpDir, "orbix.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	secretMgr, err := secrets.NewManager(tmpDir)
	if err != nil {
		t.Fatalf("new secret manager: %v", err)
	}

	store := sqlite.NewStore(db)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	logMgr := logs.NewManager(filepath.Join(tmpDir, "logs"), 0, 0)
	procMgr := process.NewManager(logMgr, logger)
	t.Cleanup(func() { procMgr.ShutdownAll(context.Background()) })

	appSvc := service.NewApplicationService(store, store, logger)
	sysSvc := service.NewSystemService(store, tmpDir, "127.0.0.1:9090")
	envSvc := service.NewEnvService(appSvc, store, secretMgr, store, logger)
	deploySvc := service.NewDeploymentService(service.DeploymentServiceConfig{
		Apps:        appSvc,
		AppRepo:     store,
		EnvService:  envSvc,
		Repo:        store,
		GitClient:   git.NewClient(),
		Runtimes:    rt.NewRegistry(python.NewEngine("")),
		ProcManager: procMgr,
		LogManager:  logMgr,
		Audit:       store,
		ReleasesDir: filepath.Join(tmpDir, "releases"),
		Logger:      logger,
	})

	srv := api.NewAdminServer(api.AdminServerDeps{
		AdminToken: token,
		Apps:       appSvc,
		System:     sysSvc,
		Env:        envSvc,
		Deploy:     deploySvc,
		Logs:       logMgr,
		Logger:     logger,
	})

	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, store, procMgr
}

func TestAdminAPISecurityAndAppLifecycle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const validToken = "super-secret-test-token-256bit"

	ts, store, _ := setupTestServer(t, validToken)

	// 1. Unauthenticated / invalid token requests must be rejected with 401.
	badClient := client.New(ts.URL, "wrong-token", client.WithClientName("test"))
	if _, err := badClient.Health(ctx); err == nil {
		t.Fatal("expected error with wrong token")
	} else {
		var apiErr *client.APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401 APIError, got %v", err)
		}
	}

	// 2. Non-loopback Host header (DNS rebinding) must be rejected with 403.
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/system/health", nil)
	req.Host = "evil.example.com"
	req.Header.Set("Authorization", "Bearer "+validToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do evil host request: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback Host header, got %d", resp.StatusCode)
	}

	// 3. Valid client health & system info.
	cli := client.New(ts.URL, validToken, client.WithClientName("cli-test"))
	health, err := cli.Health(ctx)
	if err != nil {
		t.Fatalf("health: %v", err)
	}
	if !health.DBOK || health.Status != "ok" {
		t.Fatalf("unexpected health response: %+v", health)
	}

	info, err := cli.SystemInfo(ctx)
	if err != nil {
		t.Fatalf("system info: %v", err)
	}
	if info.ApplicationCount != 0 || info.CPUCores < 1 {
		t.Fatalf("unexpected system info: %+v", info)
	}

	// 4. Create application + reject duplicate + inspect + patch + list + env/secrets + delete.
	created, err := cli.CreateApp(ctx, contracts.CreateApplicationRequest{
		Name:        "ai-agent",
		Description: "Python FastAPI AI Agent",
		RepoURL:     "https://github.com/orbix-deploy/python-agent",
		RuntimeType: "python",
	})
	if err != nil {
		t.Fatalf("create app: %v", err)
	}
	if created.ID == "" || created.Branch != "main" || created.DeployStrategy != "blue-green" {
		t.Fatalf("unexpected created app: %+v", created)
	}

	// Set env var and encrypted secret; verify API NEVER returns secret plaintext.
	if _, err := cli.SetEnv(ctx, "ai-agent", contracts.SetEnvVarRequest{Key: "APP_VERSION", Value: "1.0.0", IsSecret: false}); err != nil {
		t.Fatalf("set env: %v", err)
	}
	savedSec, err := cli.SetEnv(ctx, "ai-agent", contracts.SetEnvVarRequest{Key: "AI_API_KEY", Value: "sk-never-return-me", IsSecret: true})
	if err != nil {
		t.Fatalf("set secret: %v", err)
	}
	if savedSec.Value != "" || !savedSec.IsSecret {
		t.Fatalf("SECURITY VIOLATION: secret value leaked on set response: %+v", savedSec)
	}
	envList, err := cli.ListEnv(ctx, "ai-agent")
	if err != nil || envList.Total != 2 {
		t.Fatalf("list env failed: %+v err=%v", envList, err)
	}
	for _, item := range envList.Items {
		if item.IsSecret && item.Value != "" {
			t.Fatalf("SECURITY VIOLATION: secret value leaked on list response: %+v", item)
		}
	}

	// Duplicate name -> 409 Conflict.
	_, err = cli.CreateApp(ctx, contracts.CreateApplicationRequest{
		Name:    "ai-agent",
		RepoURL: "https://github.com/orbix-deploy/other",
	})
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on duplicate app, got %v", err)
	}

	// Embedded credentials in repo URL -> 400 Validation Error.
	_, err = cli.CreateApp(ctx, contracts.CreateApplicationRequest{
		Name:    "bad-cred-app",
		RepoURL: "https://ghp_leak@github.com/org/repo",
	})
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusBadRequest || apiErr.Field != "repo_url" {
		t.Fatalf("expected 400 validation error on repo_url, got %v", err)
	}

	// Get by name, patch, list, delete.
	fetched, err := cli.GetApp(ctx, "ai-agent")
	if err != nil || fetched.ID != created.ID {
		t.Fatalf("get by name failed: %+v, err=%v", fetched, err)
	}

	strategy := "recreate"
	updated, err := cli.UpdateApp(ctx, created.ID, contracts.UpdateApplicationRequest{DeployStrategy: &strategy})
	if err != nil || updated.DeployStrategy != "recreate" {
		t.Fatalf("patch app failed: %+v, err=%v", updated, err)
	}

	list, err := cli.ListApps(ctx)
	if err != nil || list.Total != 1 {
		t.Fatalf("expected 1 app, got %+v, err=%v", list, err)
	}

	if err := cli.DeleteApp(ctx, "ai-agent"); err != nil {
		t.Fatalf("delete app: %v", err)
	}

	events, err := store.ListRecentAuditEvents(ctx, 20)
	if err != nil || len(events) < 4 {
		t.Fatalf("expected audit events recorded, got len=%d err=%v", len(events), err)
	}
}

func runGitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func TestEndToEndPythonDeploymentBlueGreenAndFailurePreservation(t *testing.T) {
	if _, err := exec.LookPath("uv"); err != nil {
		t.Skip("uv not installed in PATH")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	const adminToken = "e2e-admin-token"
	ts, _, _ := setupTestServer(t, adminToken)
	cli := client.New(ts.URL, adminToken, client.WithClientName("e2e-test"))

	// Create a real local Python HTTP service Git repo (zero external PyPI download needed
	// so CI stays fast & deterministic; uses real uv venv + real Python stdlib HTTP server).
	repoRoot := t.TempDir()
	srcDir := filepath.Join(repoRoot, "src")
	if err := os.MkdirAll(srcDir, 0o750); err != nil {
		t.Fatal(err)
	}
	runGitCmd(t, srcDir, "init", "-b", "main")
	runGitCmd(t, srcDir, "config", "user.email", "e2e@orbix.local")
	runGitCmd(t, srcDir, "config", "user.name", "Orbix E2E")

	writeAgentVersion := func(ver string, broken bool) {
		body := fmt.Sprintf(`
import json, os
from http.server import HTTPServer, BaseHTTPRequestHandler

print("booting version=%s secret=" + os.getenv("AGENT_API_KEY", ""), flush=True)
if %s:
    raise RuntimeError("intentional broken release")

class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == "/health":
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(json.dumps({"status": "ok", "version": "%s"}).encode())
            return
        self.send_response(404)
        self.end_headers()
    def log_message(self, fmt, *args):
        print("http: " + (fmt %% args), flush=True)

port = int(os.getenv("PORT", "8000"))
HTTPServer(("127.0.0.1", port), Handler).serve_forever()
`, ver, map[bool]string{true: "True", false: "False"}[broken], ver)
		if err := os.WriteFile(filepath.Join(srcDir, "requirements.txt"), []byte("# stdlib only\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(srcDir, "main.py"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeAgentVersion("1.0.0", false)
	runGitCmd(t, srcDir, "add", ".")
	runGitCmd(t, srcDir, "commit", "-m", "release v1.0.0")

	bareDir := filepath.Join(repoRoot, "agent.git")
	runGitCmd(t, repoRoot, "clone", "--bare", srcDir, bareDir)
	runGitCmd(t, bareDir, "update-server-info")

	gitSrv := httptest.NewServer(http.FileServer(http.Dir(repoRoot)))
	defer gitSrv.Close()

	// Register app and configure encrypted secret.
	const secretVal = "sk-e2e-redacted-secret-12345"
	_, err := cli.CreateApp(ctx, contracts.CreateApplicationRequest{
		Name:           "e2e-py-agent",
		RepoURL:        gitSrv.URL + "/agent.git",
		Branch:         "main",
		RuntimeType:    "auto",
		DeployStrategy: "blue-green",
		HealthCheck:    &contracts.HealthCheckDTO{Path: "/health", IntervalSec: 2, TimeoutSec: 2, Retries: 3},
	})
	if err != nil {
		t.Fatalf("create app: %v", err)
	}
	if _, err := cli.SetEnv(ctx, "e2e-py-agent", contracts.SetEnvVarRequest{
		Key:      "AGENT_API_KEY",
		Value:    secretVal,
		IsSecret: true,
	}); err != nil {
		t.Fatalf("set secret: %v", err)
	}

	// Deploy v1.0.0 -> must succeed and respond to /health.
	dep1, err := cli.Deploy(ctx, "e2e-py-agent")
	if err != nil {
		t.Fatalf("deploy v1.0.0 failed: %v (dep=%+v)", err, dep1)
	}
	if dep1.Status != "succeeded" || dep1.AssignedPort == 0 {
		t.Fatalf("unexpected dep1: %+v", dep1)
	}

	checkHealthVersion := func(port int, wantVer string) {
		t.Helper()
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/health", port))
		if err != nil {
			t.Fatalf("GET /health on %d: %v", port, err)
		}
		defer resp.Body.Close()
		var payload map[string]string
		if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
			t.Fatalf("decode /health: %v", err)
		}
		if payload["version"] != wantVer {
			t.Fatalf("expected version %q, got %+v", wantVer, payload)
		}
	}
	checkHealthVersion(dep1.AssignedPort, "1.0.0")

	// Verify logs captured startup AND redacted AGENT_API_KEY!
	tailRes, err := cli.TailLogs(ctx, "e2e-py-agent", 50)
	if err != nil || len(tailRes.Items) == 0 {
		t.Fatalf("tail logs failed: %+v err=%v", tailRes, err)
	}
	foundRedacted := false
	for _, entry := range tailRes.Items {
		if strings.Contains(entry.Message, secretVal) {
			t.Fatalf("SECURITY VIOLATION: secret leaked in logs: %q", entry.Message)
		}
		if strings.Contains(entry.Message, "[REDACTED]") {
			foundRedacted = true
		}
	}
	if !foundRedacted {
		t.Fatalf("expected redacted secret line in logs, got %+v", tailRes.Items)
	}

	// Verify real live metrics return running PID & memory.
	metrics, err := cli.AppMetrics(ctx, "e2e-py-agent")
	if err != nil || metrics.Status != "running" || metrics.PID <= 0 {
		t.Fatalf("unexpected metrics: %+v err=%v", metrics, err)
	}

	// Push broken v2.0.0 commit -> deploy MUST fail while v1.0.0 keeps serving!
	writeAgentVersion("2.0.0-broken", true)
	runGitCmd(t, srcDir, "add", ".")
	runGitCmd(t, srcDir, "commit", "-m", "broken v2.0.0")
	runGitCmd(t, srcDir, "push", bareDir, "main")
	runGitCmd(t, bareDir, "update-server-info")

	dep2, err := cli.Deploy(ctx, "e2e-py-agent")
	if err == nil {
		t.Fatalf("expected broken v2.0.0 deployment to fail, got %+v", dep2)
	}
	if dep2.Status != "failed" {
		t.Fatalf("expected dep2 status=failed, got %q", dep2.Status)
	}

	// v1.0.0 MUST still be alive and serving on dep1.AssignedPort!
	checkHealthVersion(dep1.AssignedPort, "1.0.0")

	// Stop app cleanly and verify stopped metrics.
	if err := cli.StopApp(ctx, "e2e-py-agent"); err != nil {
		t.Fatalf("stop app: %v", err)
	}
	stoppedMetrics, err := cli.AppMetrics(ctx, "e2e-py-agent")
	if err != nil || stoppedMetrics.Status != "stopped" {
		t.Fatalf("expected stopped status, got %+v err=%v", stoppedMetrics, err)
	}
}
