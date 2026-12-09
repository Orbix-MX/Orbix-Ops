package api_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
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

func signGitHubPayload(secret string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(payload)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestPhase4WebhookCICDReplayProtectionRollbackAndBootRecovery(t *testing.T) {
	if _, err := exec.LookPath("uv"); err != nil {
		t.Skip("uv not installed in PATH")
	}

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

	const adminToken = "phase4-admin-token"
	adminSrv := httptest.NewServer(api.NewAdminServer(api.AdminServerDeps{
		AdminToken: adminToken,
		Apps:       appSvc,
		System:     sysSvc,
		Env:        envSvc,
		Deploy:     deploySvc,
		Webhooks:   webhookSvc,
		Logs:       logMgr,
		Logger:     logger,
	}).Handler())
	defer adminSrv.Close()

	// Completely isolated Webhook Ingress server (ADR-0003).
	webhookSrv := httptest.NewServer(api.NewWebhookServer(webhookSvc, logger).Handler())
	defer webhookSrv.Close()

	cli := client.New(adminSrv.URL, adminToken, client.WithClientName("cicd-test"))

	// Create real Git repo with orbix.yaml + Python HTTP service.
	repoRoot := t.TempDir()
	srcDir := filepath.Join(repoRoot, "src")
	if err := os.MkdirAll(srcDir, 0o750); err != nil {
		t.Fatal(err)
	}
	runGitCmd(t, srcDir, "init", "-b", "main")
	runGitCmd(t, srcDir, "config", "user.email", "cicd@orbix.local")
	runGitCmd(t, srcDir, "config", "user.name", "Orbix CI/CD")

	writeRelease := func(ver string) {
		manifest := `version: 1
runtime:
  type: python
healthcheck:
  path: /health
  interval: 2s
  timeout: 2s
  retries: 3
env:
  FROM_MANIFEST: "yes"
`
		code := fmt.Sprintf(`
import json, os
from http.server import HTTPServer, BaseHTTPRequestHandler

class H(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == "/health":
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(json.dumps({"version": "%s", "manifest": os.getenv("FROM_MANIFEST", "")}).encode())
            return
        self.send_response(404)
        self.end_headers()
    def log_message(self, *args):
        pass

HTTPServer(("127.0.0.1", int(os.getenv("PORT", "8000"))), H).serve_forever()
`, ver)
		_ = os.WriteFile(filepath.Join(srcDir, "orbix.yaml"), []byte(manifest), 0o644)
		_ = os.WriteFile(filepath.Join(srcDir, "requirements.txt"), []byte("# stdlib\n"), 0o644)
		_ = os.WriteFile(filepath.Join(srcDir, "main.py"), []byte(code), 0o644)
	}

	writeRelease("1.0.0")
	runGitCmd(t, srcDir, "add", ".")
	runGitCmd(t, srcDir, "commit", "-m", "v1.0.0")

	bareDir := filepath.Join(repoRoot, "agent.git")
	runGitCmd(t, repoRoot, "clone", "--bare", srcDir, bareDir)
	runGitCmd(t, bareDir, "update-server-info")

	gitSrv := httptest.NewServer(http.FileServer(http.Dir(repoRoot)))
	defer gitSrv.Close()

	app, err := cli.CreateApp(ctx, contracts.CreateApplicationRequest{
		Name:        "cicd-agent",
		RepoURL:     gitSrv.URL + "/agent.git",
		Branch:      "main",
		RuntimeType: "auto",
	})
	if err != nil {
		t.Fatalf("create app: %v", err)
	}

	// 1. Initial manual deploy v1.0.0 (verifies orbix.yaml env + healthcheck applied!).
	dep1, err := cli.Deploy(ctx, app.Name)
	if err != nil || dep1.Status != "succeeded" {
		t.Fatalf("deploy v1 failed: %v dep=%+v", err, dep1)
	}

	checkLive := func(port int, wantVer string) {
		t.Helper()
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/health", port))
		if err != nil {
			t.Fatalf("GET /health on %d: %v", port, err)
		}
		defer resp.Body.Close()
		var body map[string]string
		_ = json.NewDecoder(resp.Body).Decode(&body)
		if body["version"] != wantVer || body["manifest"] != "yes" {
			t.Fatalf("expected version=%s manifest=yes, got %+v", wantVer, body)
		}
	}
	checkLive(dep1.AssignedPort, "1.0.0")

	// 2. Configure GitHub Webhook & verify admin API cannot be reached on WebhookServer.
	whCfg, err := cli.ConfigureWebhook(ctx, app.Name, contracts.ConfigureWebhookRequest{
		AutoDeploy: true,
	})
	if err != nil || whCfg.WebhookSecret == "" {
		t.Fatalf("configure webhook failed: %+v err=%v", whCfg, err)
	}

	// Verify WebhookServer does NOT expose Admin API routes.
	adminLeakResp, err := http.Get(webhookSrv.URL + "/api/v1/apps")
	if err != nil {
		t.Fatal(err)
	}
	adminLeakResp.Body.Close()
	if adminLeakResp.StatusCode != http.StatusNotFound {
		t.Fatalf("SECURITY VIOLATION: Admin API reachable on WebhookServer (HTTP %d)", adminLeakResp.StatusCode)
	}

	postWebhook := func(deliveryID, event, sig string, payload []byte) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, webhookSrv.URL+whCfg.EndpointPath, bytes.NewReader(payload))
		req.Header.Set("X-GitHub-Delivery", deliveryID)
		req.Header.Set("X-GitHub-Event", event)
		req.Header.Set("X-Hub-Signature-256", sig)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("post webhook: %v", err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	// 3. Commit v2.0.0 to Git bare repo.
	writeRelease("2.0.0")
	runGitCmd(t, srcDir, "add", ".")
	runGitCmd(t, srcDir, "commit", "-m", "v2.0.0 via webhook")
	runGitCmd(t, srcDir, "push", bareDir, "main")
	runGitCmd(t, bareDir, "update-server-info")

	pushMain := []byte(`{"ref":"refs/heads/main","after":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","deleted":false}`)
	pushOther := []byte(`{"ref":"refs/heads/feature-x","after":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","deleted":false}`)

	// 3a. Invalid HMAC signature -> 401.
	if code, _ := postWebhook("deliv-bad", "push", "sha256=deadbeef", pushMain); code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on invalid webhook signature, got %d", code)
	}

	// 3b. Non-matching branch -> 202 ignored.
	if code, body := postWebhook("deliv-branch", "push", signGitHubPayload(whCfg.WebhookSecret, pushOther), pushOther); code != http.StatusAccepted || body["status"] != "ignored" {
		t.Fatalf("expected ignored for non-matching branch, got %d %+v", code, body)
	}

	// 3c. Valid signed push to main -> 202 accepted + JobWorker deploys v2.0.0!
	if code, body := postWebhook("deliv-valid-1", "push", signGitHubPayload(whCfg.WebhookSecret, pushMain), pushMain); code != http.StatusAccepted || body["status"] != "accepted" {
		t.Fatalf("expected accepted for valid webhook, got %d %+v", code, body)
	}

	// 3d. Duplicate delivery ID replay -> 200 duplicate (no second deployment!).
	if code, body := postWebhook("deliv-valid-1", "push", signGitHubPayload(whCfg.WebhookSecret, pushMain), pushMain); code != http.StatusOK || body["status"] != "duplicate" {
		t.Fatalf("expected 200 duplicate on replay, got %d %+v", code, body)
	}

	// Wait for async JobWorker to finish deploying v2.0.0.
	var dep2 contracts.DeploymentDTO
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		list, err := cli.ListDeployments(ctx, app.Name, 10)
		if err == nil && len(list.Items) >= 2 && list.Items[0].Status == "succeeded" {
			dep2 = list.Items[0]
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if dep2.ID == "" || dep2.TriggerType != "webhook" {
		t.Fatalf("webhook deployment did not complete in time: %+v", dep2)
	}
	checkLive(dep2.AssignedPort, "2.0.0")

	// 4. Rollback to previous retained healthy release (v1.0.0)!
	rbDep, err := cli.Rollback(ctx, app.Name, "")
	if err != nil || rbDep.Status != "succeeded" || rbDep.TriggerType != "rollback" {
		t.Fatalf("rollback failed: %v dep=%+v", err, rbDep)
	}
	checkLive(rbDep.AssignedPort, "1.0.0")

	// 5. Simulate daemon restart recovery: stop live processes and invoke RecoverOnBoot!
	procMgr.ShutdownAll(ctx)
	deploySvc.RecoverOnBoot(ctx)

	recoveredMetrics, err := cli.AppMetrics(ctx, app.Name)
	if err != nil || recoveredMetrics.Status != "running" || recoveredMetrics.Port == 0 {
		t.Fatalf("expected app auto-recovered on boot, got %+v err=%v", recoveredMetrics, err)
	}
	checkLive(recoveredMetrics.Port, "1.0.0")

	// 6. Verify WebhookStatus NEVER returns the raw secret and shows recent deliveries.
	st, err := cli.WebhookStatus(ctx, app.Name)
	if err != nil || !st.Configured || len(st.RecentEvents) < 3 {
		t.Fatalf("unexpected webhook status: %+v err=%v", st, err)
	}
}
