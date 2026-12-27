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
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/secrets"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite"
	"github.com/orbix-deploy/orbix-deploy/internal/api"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
	"github.com/orbix-deploy/orbix-deploy/pkg/client"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

// TestWebhookWatchPathsMonorepoFilter exercises the GitHub push path filter end to end over real
// SQLite and real HTTP servers. The job worker is never started: accepted deliveries only enqueue.
func TestWebhookWatchPathsMonorepoFilter(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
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

	appSvc := service.NewApplicationService(store, store, logger)
	envSvc := service.NewEnvService(appSvc, store, secretMgr, store, logger)
	jobWorker := service.NewJobWorker(store, nil, logger)
	webhookSvc := service.NewWebhookService(service.WebhookServiceConfig{
		Apps:       appSvc,
		AppRepo:    store,
		EnvService: envSvc,
		Repo:       store,
		Worker:     jobWorker,
		Audit:      store,
		Logger:     logger,
	})

	const adminToken = "watch-paths-admin-token"
	adminSrv := httptest.NewServer(api.NewAdminServer(api.AdminServerDeps{
		AdminToken: adminToken,
		Apps:       appSvc,
		Env:        envSvc,
		Webhooks:   webhookSvc,
		Logger:     logger,
	}).Handler())
	defer adminSrv.Close()
	webhookSrv := httptest.NewServer(api.NewWebhookServer(webhookSvc, logger).Handler())
	defer webhookSrv.Close()

	cli := client.New(adminSrv.URL, adminToken, client.WithClientName("watch-paths-test"))

	app, err := cli.CreateApp(ctx, contracts.CreateApplicationRequest{
		Name:        "recolecta-api",
		RepoURL:     "https://github.com/example/monorepo.git",
		Branch:      "main",
		RuntimeType: "node",
	})
	if err != nil {
		t.Fatalf("create app: %v", err)
	}

	paths := []string{"Recolecta-Server/", "pnpm-lock.yaml"}
	whCfg, err := cli.ConfigureWebhook(ctx, app.Name, contracts.ConfigureWebhookRequest{AutoDeploy: true, WatchPaths: &paths})
	if err != nil || whCfg.WebhookSecret == "" {
		t.Fatalf("configure webhook: %+v err=%v", whCfg, err)
	}
	if want := []string{"Recolecta-Server/**", "pnpm-lock.yaml"}; fmt.Sprint(whCfg.WatchPaths) != fmt.Sprint(want) {
		t.Fatalf("configure watch_paths = %v, want %v", whCfg.WatchPaths, want)
	}

	post := func(deliveryID string, payload string) map[string]any {
		t.Helper()
		body := []byte(payload)
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, webhookSrv.URL+whCfg.EndpointPath, bytes.NewReader(body))
		req.Header.Set("X-GitHub-Delivery", deliveryID)
		req.Header.Set("X-GitHub-Event", "push")
		req.Header.Set("X-Hub-Signature-256", signGitHubPayload(whCfg.WebhookSecret, body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("post webhook: %v", err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return out
	}
	push := func(files ...string) string {
		quoted := make([]string, len(files))
		for i, f := range files {
			quoted[i] = fmt.Sprintf("%q", f)
		}
		return fmt.Sprintf(`{"ref":"refs/heads/main","after":"abc123","deleted":false,"commits":[{"added":[],"modified":[%s],"removed":[]}]}`,
			strings.Join(quoted, ","))
	}

	// Web-only change: ignored by the API app.
	if out := post("d-web", push("Recolecta-Web/src/App.tsx")); out["status"] != "ignored" {
		t.Fatalf("web-only push: expected ignored, got %+v", out)
	}
	// Server change: accepted.
	if out := post("d-api", push("Recolecta-Server/controllers/user.js")); out["status"] != "accepted" {
		t.Fatalf("server push: expected accepted, got %+v", out)
	}
	// Shared root file: accepted.
	if out := post("d-lock", push("pnpm-lock.yaml")); out["status"] != "accepted" {
		t.Fatalf("lockfile push: expected accepted, got %+v", out)
	}
	// No commit list (e.g. new branch / force push): fail open.
	if out := post("d-empty", `{"ref":"refs/heads/main","after":"def456","deleted":false,"commits":[]}`); out["status"] != "accepted" {
		t.Fatalf("empty commits push: expected fail-open accepted, got %+v", out)
	}

	// Reconfiguring (secret rotation) without watch_paths must keep the filter.
	whCfg2, err := cli.ConfigureWebhook(ctx, app.Name, contracts.ConfigureWebhookRequest{AutoDeploy: true})
	if err != nil {
		t.Fatalf("reconfigure webhook: %v", err)
	}
	if len(whCfg2.WatchPaths) != 2 {
		t.Fatalf("rotation dropped watch_paths: %v", whCfg2.WatchPaths)
	}
	whCfg = whCfg2

	// Dedicated endpoint updates paths without rotating the secret.
	res, err := cli.SetWebhookWatchPaths(ctx, app.Name, contracts.SetWebhookWatchPathsRequest{WatchPaths: []string{"Recolecta-Web/**"}})
	if err != nil || fmt.Sprint(res.WatchPaths) != "[Recolecta-Web/**]" {
		t.Fatalf("set watch paths: %+v err=%v", res, err)
	}
	if out := post("d-web-2", push("Recolecta-Web/src/App.tsx")); out["status"] != "accepted" {
		t.Fatalf("web push after path change (same secret): expected accepted, got %+v", out)
	}

	st, err := cli.WebhookStatus(ctx, app.Name)
	if err != nil || fmt.Sprint(st.WatchPaths) != "[Recolecta-Web/**]" {
		t.Fatalf("status watch_paths: %+v err=%v", st.WatchPaths, err)
	}

	// Invalid pattern -> validation error, filter unchanged.
	if _, err := cli.SetWebhookWatchPaths(ctx, app.Name, contracts.SetWebhookWatchPathsRequest{WatchPaths: []string{"../etc/**"}}); err == nil {
		t.Fatal("expected validation error for '..' pattern")
	}

	// Clearing the filter: every push deploys again.
	if res, err := cli.SetWebhookWatchPaths(ctx, app.Name, contracts.SetWebhookWatchPathsRequest{WatchPaths: []string{}}); err != nil || len(res.WatchPaths) != 0 {
		t.Fatalf("clear watch paths: %+v err=%v", res, err)
	}
	if out := post("d-readme", push("README.md")); out["status"] != "accepted" {
		t.Fatalf("push after clearing filter: expected accepted, got %+v", out)
	}
}
