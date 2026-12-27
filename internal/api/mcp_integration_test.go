package api_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite"
	"github.com/orbix-deploy/orbix-deploy/internal/api"
	"github.com/orbix-deploy/orbix-deploy/internal/config"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
	"github.com/orbix-deploy/orbix-deploy/pkg/client"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

// The whole path with the real services: an administrator grants access over the Admin API, an agent
// reads over MCP, and turning the flag off, disconnecting or revoking ends its open follow.
func TestMCPEndToEndWithAdminAPI(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "orbix.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store := sqlite.NewStore(db)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	logMgr := logs.NewManager(t.TempDir(), 0, 0)
	registry := service.NewAgentSessionRegistry(nil)
	apps := service.NewApplicationService(store, store, logger)
	apps.SetAgentAccessNotifier(registry)
	tokens := service.NewAgentTokenService(service.AgentTokenServiceConfig{Repo: store, Apps: apps, Audit: store, Notifier: registry, Logger: logger})
	deploys := service.NewDeploymentService(service.DeploymentServiceConfig{Apps: apps, AppRepo: store, Repo: store, LogManager: logMgr, Audit: store, Logger: logger})

	listener, err := api.StartMCPListener(config.MCPConfig{Enabled: true, Addr: "127.0.0.1:0"}, api.MCPServerDeps{
		Verifier: tokens, Sessions: registry, Apps: apps, Deployments: deploys, Logs: logMgr, Audit: store, Logger: logger,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Shutdown(context.Background()) })
	adminSrv := httptest.NewServer(api.NewAdminServer(api.AdminServerDeps{
		AdminToken: mcpTestAdminToken, Apps: apps, Deploy: deploys, Logs: logMgr, Logger: logger, AgentTokens: tokens, AgentSessions: registry,
	}).Handler())
	t.Cleanup(adminSrv.Close)
	admin := client.New(adminSrv.URL, mcpTestAdminToken)

	app, err := admin.CreateApp(ctx, contracts.CreateApplicationRequest{Name: "api", RepoURL: "https://example.com/api.git"})
	if err != nil {
		t.Fatal(err)
	}
	created, err := admin.CreateAgentToken(ctx, contracts.CreateAgentTokenRequest{Name: "bot", Apps: []string{"api"}})
	if err != nil {
		t.Fatal(err)
	}
	logMgr.Append(app.ID, "stdout", "hello", "")

	env := &mcpEnv{t: t, sessions: registry, url: "http://" + listener.Addr().String() + "/mcp"}
	dial := func(token string) (*mcp.ClientSession, error) {
		return env.dial(bearerTransport{token: token}, mcpWithSessions, "e2e-agent")
	}
	if _, err := dial(mcpTestAdminToken); err == nil {
		t.Fatal("the admin token opened an MCP session")
	}
	agent, err := dial(created.Plaintext)
	if err != nil {
		t.Fatal(err)
	}
	if got := env.call(agent, "get_logs", args{"app": "api"}); got.Error.Code != "log_access_disabled" {
		t.Fatalf("flag is off by default: %s", got.text)
	}
	if _, err := admin.SetAgentLogAccess(ctx, "api", true); err != nil {
		t.Fatal(err)
	}
	if got := env.call(agent, "get_logs", args{"app": "api"}); len(got.Entries) != 1 || got.Entries[0].Message != "hello" {
		t.Fatalf("get_logs: %s", got.text)
	}

	cutFollow := func(name, want string, cut func(sessionID string) error) {
		t.Helper()
		type result struct {
			reply toolReply
			err   error
		}
		done := make(chan result, 1)
		go func() {
			reply, err := callTool(agent, "follow_logs", args{"app": "api", "wait_seconds": 30})
			done <- result{reply, err}
		}()
		var id string
		eventually(t, name+": the follow in the admin view", func() bool {
			list, err := admin.ListAgentSessions(ctx)
			if err != nil || !list.MCPEnabled || len(list.Items) != 1 || list.Items[0].OpenFollows != 1 || list.ConnectedCount != 1 {
				return false
			}
			id = list.Items[0].ID
			return list.Items[0].ClientName == "e2e-agent" && list.Items[0].TokenName == "bot"
		})
		start := time.Now()
		if err := cut(id); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := <-done
		if elapsed := time.Since(start); got.err != nil || got.reply.Error.Code != want || elapsed >= time.Second {
			t.Errorf("%s after %s: %s, %v; want %s", name, elapsed, got.reply.text, got.err, want)
		}
	}
	cutFollow("flag off", "log_access_disabled", func(string) error {
		_, err := admin.SetAgentLogAccess(ctx, "api", false)
		return err
	})
	if _, err := admin.SetAgentLogAccess(ctx, "api", true); err != nil {
		t.Fatal(err)
	}
	cutFollow("disconnect", "session_disconnected", func(id string) error { return admin.DisconnectAgentSession(ctx, id) })
	if agent, err = dial(created.Plaintext); err != nil {
		t.Fatalf("a disconnected agent may come back until its token is revoked: %v", err)
	}
	cutFollow("revoke", "invalid_token", func(string) error { return admin.RevokeAgentToken(ctx, created.Token.ID) })
	if _, err := dial(created.Plaintext); err == nil {
		t.Fatal("a revoked token opened an MCP session")
	}

	list, err := admin.ListAgentSessions(ctx)
	if err != nil || len(list.Items) != 0 || len(list.Activity) != 1 || list.Activity[0].Entries != 1 {
		t.Errorf("after revoking: %+v, %v", list, err)
	}
	req, _ := http.NewRequest(http.MethodGet, adminSrv.URL+"/api/v1/agent-sessions", nil)
	req.Header.Set("Authorization", "Bearer "+created.Plaintext)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("agent token on the Admin API: status %d, want 401", res.StatusCode)
	}
}
