package api_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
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

func TestAzureDevOpsWebhookAndPerAppGitToken(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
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
	webhookSvc := service.NewWebhookService(service.WebhookServiceConfig{
		Apps:       appSvc,
		AppRepo:    store,
		EnvService: envSvc,
		Repo:       store,
		Worker:     jobWorker,
		Audit:      store,
		Logger:     logger,
	})

	const adminToken = "azure-admin-token"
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

	webhookSrv := httptest.NewServer(api.NewWebhookServer(webhookSvc, logger).Handler())
	defer webhookSrv.Close()

	cli := client.New(adminSrv.URL, adminToken, client.WithClientName("azure-test"))

	// 1. Create app pointing to an Azure DevOps Repos HTTPS URL.
	app, err := cli.CreateApp(ctx, contracts.CreateApplicationRequest{
		Name:        "azure-ai-agent",
		RepoURL:     "https://dev.azure.com/myorg/myproject/_git/ai-agent",
		Branch:      "main",
		RuntimeType: "python",
	})
	if err != nil {
		t.Fatalf("create azure app: %v", err)
	}

	// 2. Store, check, resolve, and delete per-app encrypted Git PAT.
	st0, err := cli.GetAppGitTokenStatus(ctx, app.Name)
	if err != nil || st0.Configured {
		t.Fatalf("expected git token unconfigured initially, got %+v err=%v", st0, err)
	}
	st1, err := cli.SetAppGitToken(ctx, app.Name, "azdo-pat-super-secret-value")
	if err != nil || !st1.Configured {
		t.Fatalf("set git token failed: %+v err=%v", st1, err)
	}
	if got := envSvc.ResolveGitToken(ctx, app.ID); got != "azdo-pat-super-secret-value" {
		t.Fatalf("expected resolved PAT, got %q", got)
	}
	if err := cli.DeleteAppGitToken(ctx, app.Name); err != nil {
		t.Fatalf("delete git token: %v", err)
	}
	if got := envSvc.ResolveGitToken(ctx, app.ID); got != "" {
		t.Fatalf("expected empty PAT after delete, got %q", got)
	}

	// 3. Configure webhook & verify Azure endpoint path returned.
	whCfg, err := cli.ConfigureWebhook(ctx, app.Name, contracts.ConfigureWebhookRequest{
		AutoDeploy: true,
	})
	if err != nil || whCfg.AzureEndpointPath != "/webhooks/azure/"+app.ID {
		t.Fatalf("unexpected azure webhook config: %+v err=%v", whCfg, err)
	}

	postAzure := func(authHeader, tokenHeader string, body []byte) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, webhookSrv.URL+whCfg.AzureEndpointPath, bytes.NewReader(body))
		if authHeader != "" {
			req.Header.Set("Authorization", authHeader)
		}
		if tokenHeader != "" {
			req.Header.Set("X-Orbix-Webhook-Token", tokenHeader)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("post azure webhook: %v", err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	basicAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("orbix:"+whCfg.WebhookSecret))
	pushMain := []byte(`{
		"id": "03c164c2-8912-4d5e-8009-3707d5f83734",
		"eventType": "git.pushed",
		"resource": {
			"refUpdates": [
				{"name": "refs/heads/main", "oldObjectId": "1111111111111111111111111111111111111111", "newObjectId": "2222222222222222222222222222222222222222"}
			]
		}
	}`)
	pushOtherBranch := []byte(`{
		"id": "11111111-2222-3333-4444-555555555555",
		"eventType": "git.pushed",
		"resource": {
			"refUpdates": [
				{"name": "refs/heads/develop", "oldObjectId": "1111", "newObjectId": "3333"}
			]
		}
	}`)
	deleteMain := []byte(`{
		"id": "99999999-2222-3333-4444-555555555555",
		"eventType": "git.pushed",
		"resource": {
			"refUpdates": [
				{"name": "refs/heads/main", "oldObjectId": "1111", "newObjectId": "0000000000000000000000000000000000000000"}
			]
		}
	}`)

	// 3a. Invalid credentials -> 401.
	if code, _ := postAzure("Basic badcreds", "", pushMain); code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on invalid Azure auth, got %d", code)
	}

	// 3b. Non-matching branch with X-Orbix-Webhook-Token -> 202 ignored.
	if code, body := postAzure("", whCfg.WebhookSecret, pushOtherBranch); code != http.StatusAccepted || body["status"] != "ignored" {
		t.Fatalf("expected ignored for develop branch, got %d %+v", code, body)
	}

	// 3c. Branch deletion -> 202 ignored.
	if code, body := postAzure(basicAuth, "", deleteMain); code != http.StatusAccepted || body["status"] != "ignored" {
		t.Fatalf("expected ignored for branch deletion, got %d %+v", code, body)
	}

	// 3d. Valid Azure DevOps git.pushed with Basic Auth -> 202 accepted + job queued!
	if code, body := postAzure(basicAuth, "", pushMain); code != http.StatusAccepted || body["status"] != "accepted" || body["job_id"] == "" {
		t.Fatalf("expected accepted + job_id for valid Azure push, got %d %+v", code, body)
	}

	// 3e. Duplicate replay of same Azure event ID -> 200 duplicate!
	if code, body := postAzure(basicAuth, "", pushMain); code != http.StatusOK || body["status"] != "duplicate" {
		t.Fatalf("expected 200 duplicate on Azure replay, got %d %+v", code, body)
	}
}
