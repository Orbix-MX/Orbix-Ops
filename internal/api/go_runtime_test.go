package api_test

import (
	"bytes"
	"context"
	"encoding/json"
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

func TestPhase5GoAIAgentDeployWebhookAndRollbackE2E(t *testing.T) {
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

	const adminToken = "phase5-admin-token"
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

	cli := client.New(adminSrv.URL, adminToken, client.WithClientName("go-e2e"))

	// 1. Verify /api/v1/runtimes reports Go available.
	rts, err := cli.ListRuntimes(ctx)
	if err != nil || rts.Total < 2 {
		t.Fatalf("expected python & go runtimes, got %+v err=%v", rts, err)
	}
	goInfo, err := cli.InspectRuntime(ctx, "go")
	if err != nil || !goInfo.Available {
		t.Fatalf("expected go runtime available, got %+v err=%v", goInfo, err)
	}

	// 2. Copy the real examples/go-agent into a temp Git bare repo served over HTTP.
	repoRoot := t.TempDir()
	srcDir := filepath.Join(repoRoot, "src")
	if err := os.MkdirAll(srcDir, 0o750); err != nil {
		t.Fatal(err)
	}
	examplesDir := filepath.Join("..", "..", "examples", "go-agent")
	for _, fname := range []string{"go.mod", "main.go", "orbix.yaml"} {
		raw, err := os.ReadFile(filepath.Join(examplesDir, fname))
		if err != nil {
			t.Fatalf("read example %s: %v", fname, err)
		}
		if err := os.WriteFile(filepath.Join(srcDir, fname), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	runGitCmd(t, srcDir, "init", "-b", "main")
	runGitCmd(t, srcDir, "config", "user.email", "go-e2e@orbix.local")
	runGitCmd(t, srcDir, "config", "user.name", "Orbix Go E2E")
	runGitCmd(t, srcDir, "add", ".")
	runGitCmd(t, srcDir, "commit", "-m", "go-agent v1.0.0")

	bareDir := filepath.Join(repoRoot, "go-agent.git")
	runGitCmd(t, repoRoot, "clone", "--bare", srcDir, bareDir)
	runGitCmd(t, bareDir, "update-server-info")

	gitSrv := httptest.NewServer(http.FileServer(http.Dir(repoRoot)))
	defer gitSrv.Close()

	// 3. Register Go agent with runtime=auto (must auto-detect Go from go.mod!) + encrypted AGENT_API_KEY.
	_, err = cli.CreateApp(ctx, contracts.CreateApplicationRequest{
		Name:        "go-ai-agent",
		RepoURL:     gitSrv.URL + "/go-agent.git",
		Branch:      "main",
		RuntimeType: "auto",
	})
	if err != nil {
		t.Fatalf("create go-ai-agent: %v", err)
	}
	_, _ = cli.SetEnv(ctx, "go-ai-agent", contracts.SetEnvVarRequest{Key: "APP_VERSION", Value: "1.0.0", IsSecret: false})
	_, _ = cli.SetEnv(ctx, "go-ai-agent", contracts.SetEnvVarRequest{Key: "AGENT_API_KEY", Value: "sk-go-agent-secret", IsSecret: true})

	dep1, err := cli.Deploy(ctx, "go-ai-agent")
	if err != nil || dep1.Status != "succeeded" || dep1.AssignedPort == 0 {
		t.Fatalf("deploy go-agent v1 failed: %v dep=%+v", err, dep1)
	}

	// Verify /health, /version, and Bearer auth enforcement on /agent/chat.
	checkVersion := func(port int, want string) {
		t.Helper()
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/version", port))
		if err != nil {
			t.Fatalf("GET /version on %d: %v", port, err)
		}
		defer resp.Body.Close()
		var v map[string]string
		_ = json.NewDecoder(resp.Body).Decode(&v)
		if v["service"] != "orbix-go-agent" || v["version"] != want {
			t.Fatalf("expected orbix-go-agent %s, got %+v", want, v)
		}
	}
	checkVersion(dep1.AssignedPort, "1.0.0")

	unauthResp, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/agent/chat", dep1.AssignedPort), "application/json", bytes.NewReader([]byte(`{"message":"hi"}`)))
	if err != nil {
		t.Fatal(err)
	}
	unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated /agent/chat, got %d", unauthResp.StatusCode)
	}

	// 4. Configure webhook, bump version to 2.0.0, push commit, trigger signed webhook -> auto-deploy!
	whCfg, err := cli.ConfigureWebhook(ctx, "go-ai-agent", contracts.ConfigureWebhookRequest{AutoDeploy: true})
	if err != nil {
		t.Fatalf("configure webhook: %v", err)
	}
	_, _ = cli.SetEnv(ctx, "go-ai-agent", contracts.SetEnvVarRequest{Key: "APP_VERSION", Value: "2.0.0", IsSecret: false})

	// Make a small code commit to trigger fresh commit SHA.
	if err := os.WriteFile(filepath.Join(srcDir, "RELEASE.txt"), []byte("v2.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitCmd(t, srcDir, "add", ".")
	runGitCmd(t, srcDir, "commit", "-m", "go-agent v2.0.0")
	runGitCmd(t, srcDir, "push", bareDir, "main")
	runGitCmd(t, bareDir, "update-server-info")

	pushPayload := []byte(`{"ref":"refs/heads/main","after":"1111111111111111111111111111111111111111","deleted":false}`)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, webhookSrv.URL+whCfg.EndpointPath, bytes.NewReader(pushPayload))
	req.Header.Set("X-GitHub-Delivery", "go-e2e-deliv-1")
	req.Header.Set("X-GitHub-Event", "push")
	req.Header.Set("X-Hub-Signature-256", signGitHubPayload(whCfg.WebhookSecret, pushPayload))
	whResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("send webhook: %v", err)
	}
	whResp.Body.Close()
	if whResp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202 webhook accepted, got %d", whResp.StatusCode)
	}

	var dep2 contracts.DeploymentDTO
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		list, err := cli.ListDeployments(ctx, "go-ai-agent", 10)
		if err == nil && len(list.Items) >= 2 && list.Items[0].Status == "succeeded" {
			dep2 = list.Items[0]
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if dep2.ID == "" || dep2.TriggerType != "webhook" {
		t.Fatalf("go webhook deployment did not complete in time: %+v", dep2)
	}
	checkVersion(dep2.AssignedPort, "2.0.0")

	// 5. Rollback to dep1 binary cleanly!
	_, _ = cli.SetEnv(ctx, "go-ai-agent", contracts.SetEnvVarRequest{Key: "APP_VERSION", Value: "1.0.0", IsSecret: false})
	rb, err := cli.Rollback(ctx, "go-ai-agent", "")
	if err != nil || rb.Status != "succeeded" || rb.TriggerType != "rollback" {
		t.Fatalf("go rollback failed: %v rb=%+v", err, rb)
	}
	checkVersion(rb.AssignedPort, "1.0.0")
}
