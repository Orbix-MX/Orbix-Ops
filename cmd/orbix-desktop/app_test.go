package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

func TestDesktopAppBindingsAndDaemonIndependenceOnClose(t *testing.T) {
	t.Parallel()

	const token = "desktop-test-token-256bit"
	var daemonRequests atomic.Int32

	// Real loopback HTTP server speaking the orbixd Admin API contract.
	daemonSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		daemonRequests.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("X-Orbix-Client") != "desktop" {
			t.Errorf("expected X-Orbix-Client=desktop, got %q", r.Header.Get("X-Orbix-Client"))
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/system/health":
			_ = json.NewEncoder(w).Encode(contracts.HealthResponse{Status: "ok", Version: "0.1.0-test", DBOK: true})
		case "/api/v1/apps":
			_ = json.NewEncoder(w).Encode(contracts.ApplicationListResponse{
				Items: []contracts.ApplicationDTO{{ID: "app-1", Name: "python-ai-agent", RuntimeType: "python", DesiredState: "running"}},
				Total: 1,
			})
		case "/api/v1/runtimes":
			_ = json.NewEncoder(w).Encode(contracts.RuntimeListResponse{
				Items: []contracts.RuntimeInfoDTO{
					{Type: "python", Available: true, Detail: "ready"},
					{Type: "go", Available: true, Detail: "ready"},
				},
				Total: 2,
			})
		case "/api/v1/system/update":
			_ = json.NewEncoder(w).Encode(contracts.UpdateStatusDTO{
				CurrentVersion:  "0.1.0",
				State:           "available",
				UpdateAvailable: true,
				ApplyMode:       "in_place",
				CanSelfApply:    true,
				Policy: contracts.UpdatePolicyDTO{
					Repo:             "Orbix-MX/Orbix-Ops",
					Mode:             "manual",
					Channel:          "stable",
					CheckIntervalSec: 21600,
				},
				Latest: &contracts.ReleaseInfoDTO{
					TagName:   "v0.2.0",
					Version:   "0.2.0",
					AssetName: "orbix-deploy-0.2.0-windows-amd64.zip",
				},
			})
		case "/api/v1/proxy/status":
			_ = json.NewEncoder(w).Encode(contracts.ProxyStatusDTO{
				CaddyRunning:    true,
				CaddyProxyAddr:  "127.0.0.1:20180",
				CaddyRouteCount: 2,
				Nginx: contracts.NginxStatusDTO{
					Supported:       true,
					Enabled:         false,
					BridgeInstalled: true,
					ReloadMode:      "systemd_path",
					SitesDir:        "/var/lib/orbix/nginx/sites",
					TLSMode:         "none",
					CertbotFound:    true,
					NginxVersion:    "nginx/1.24.0",
					ManagedSites:    []string{},
				},
			})
		case "/api/v1/proxy/nginx/setup":
			var req contracts.NginxSetupRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if !req.Enabled {
				w.WriteHeader(http.StatusConflict)
				_ = json.NewEncoder(w).Encode(contracts.ErrorResponse{
					Code:    "conflict",
					Message: "cannot disable nginx while domains use nginx_https: app.example.com",
				})
				return
			}
			_ = json.NewEncoder(w).Encode(contracts.NginxStatusDTO{
				Supported:       true,
				Enabled:         req.Enabled,
				BridgeInstalled: true,
				TLSMode:         req.TLSMode,
				CertbotEmail:    req.CertbotEmail,
				CertbotFound:    true,
				NginxVersion:    "nginx/1.24.0",
				ManagedSites:    []string{"app.example.com"},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer daemonSrv.Close()

	// Write realistic local config.json and admin.token into a temp data dir.
	dataDir := t.TempDir()
	adminAddr := strings.TrimPrefix(daemonSrv.URL, "http://")
	if err := os.WriteFile(filepath.Join(dataDir, "config.json"), []byte(`{"admin_addr":"`+adminAddr+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "admin.token"), []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	app := NewDesktopApp()
	conn := app.Reconnect(dataDir, "")
	if !conn.Connected {
		t.Fatalf("expected desktop app to connect to daemon, got %+v", conn)
	}

	apps, err := app.ListApps()
	if err != nil || apps.Total != 1 || apps.Items[0].Name != "python-ai-agent" {
		t.Fatalf("unexpected ListApps: %+v err=%v", apps, err)
	}

	rts, err := app.ListRuntimes()
	if err != nil || rts.Total != 2 {
		t.Fatalf("unexpected ListRuntimes: %+v err=%v", rts, err)
	}

	upd, err := app.GetUpdateStatus()
	if err != nil || !upd.UpdateAvailable || upd.Latest == nil || upd.Latest.Version != "0.2.0" {
		t.Fatalf("unexpected GetUpdateStatus: %+v err=%v", upd, err)
	}
	if build := app.GetDesktopBuildInfo(); build.Version == "" {
		t.Fatalf("expected non-empty desktop build version: %+v", build)
	}

	proxySt, err := app.GetProxyStatus()
	if err != nil || !proxySt.CaddyRunning || !proxySt.Nginx.Supported || !proxySt.Nginx.BridgeInstalled {
		t.Fatalf("unexpected GetProxyStatus: %+v err=%v", proxySt, err)
	}

	nginxSt, err := app.SetupNginx(contracts.NginxSetupRequest{
		Enabled:      true,
		TLSMode:      "certbot",
		CertbotEmail: "ops@example.com",
	})
	if err != nil || !nginxSt.Enabled || nginxSt.TLSMode != "certbot" || nginxSt.CertbotEmail != "ops@example.com" {
		t.Fatalf("unexpected SetupNginx enable: %+v err=%v", nginxSt, err)
	}

	if _, err := app.SetupNginx(contracts.NginxSetupRequest{Enabled: false, TLSMode: "none"}); err == nil || !strings.Contains(err.Error(), "app.example.com") {
		t.Fatalf("expected conflict error with domain list on disable, got: %v", err)
	}

	// Closing the Desktop UI MUST NOT send any stop/shutdown signal to orbixd!
	beforeShutdown := daemonRequests.Load()
	app.Shutdown(context.Background())
	afterShutdown := daemonRequests.Load()
	if afterShutdown != beforeShutdown {
		t.Fatalf("Shutdown sent unexpected requests to daemon (%d -> %d)", beforeShutdown, afterShutdown)
	}

	// Verify daemon is still completely alive and serving after UI closed.
	health, err := app.GetHealth()
	if err != nil || !health.DBOK {
		t.Fatalf("expected daemon still healthy after UI shutdown: %+v err=%v", health, err)
	}
}

func TestDesktopAppAgentLogAccessTokensAndSessions(t *testing.T) {
	t.Parallel()

	const adminToken = "desktop-agent-test-token"
	now := time.Date(2026, 12, 27, 15, 0, 0, 0, time.UTC)

	var (
		revokedTokenID        string
		disconnectedSessionID string
	)

	daemonSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+adminToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("X-Orbix-Client") != "desktop" {
			t.Errorf("expected X-Orbix-Client=desktop, got %q", r.Header.Get("X-Orbix-Client"))
		}
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/system/health":
			_ = json.NewEncoder(w).Encode(contracts.HealthResponse{Status: "ok", Version: "0.5.0-test", DBOK: true})

		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/apps/api/agent-log-access":
			var req contracts.AgentLogAccessRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Enabled == nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(contracts.ErrorResponse{Code: "invalid_request", Message: "enabled is required"})
				return
			}
			_ = json.NewEncoder(w).Encode(contracts.ApplicationDTO{
				ID:             "app-1",
				Name:           "api",
				RuntimeType:    "go",
				AgentLogAccess: *req.Enabled,
			})

		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/apps/missing/agent-log-access":
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(contracts.ErrorResponse{Code: "not_found", Message: "application not found"})

		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/agent-tokens":
			_ = json.NewEncoder(w).Encode(contracts.AgentTokenListResponse{
				Items: []contracts.AgentTokenDTO{
					{
						ID:        "tok12345",
						Name:      "ci-bot",
						Scopes:    []string{"logs:read"},
						AllApps:   false,
						Apps:      []string{"api"},
						Status:    "active",
						CreatedAt: now,
						ExpiresAt: now.Add(90 * 24 * time.Hour),
					},
				},
				Total: 1,
			})

		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/agent-tokens":
			var req contracts.CreateAgentTokenRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			allApps := len(req.Apps) == 1 && req.Apps[0] == "*"
			apps := req.Apps
			if allApps {
				apps = nil
			}
			_ = json.NewEncoder(w).Encode(contracts.CreateAgentTokenResponse{
				Token: contracts.AgentTokenDTO{
					ID:        "tok99999",
					Name:      req.Name,
					Scopes:    []string{"logs:read"},
					AllApps:   allApps,
					Apps:      apps,
					Status:    "active",
					CreatedAt: now,
					ExpiresAt: now.Add(time.Duration(req.ExpiresInDays) * 24 * time.Hour),
				},
				Plaintext: "orbx_agt_tok99999_example_plaintext_token",
			})

		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/v1/agent-tokens/"):
			revokedTokenID = strings.TrimPrefix(r.URL.Path, "/api/v1/agent-tokens/")
			w.WriteHeader(http.StatusNoContent)

		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/agent-sessions":
			_ = json.NewEncoder(w).Encode(contracts.AgentSessionListResponse{
				MCPEnabled:     true,
				ConnectedCount: 1,
				Items: []contracts.AgentSessionDTO{
					{
						ID:             "sess-1",
						TokenID:        "tok12345",
						TokenName:      "ci-bot",
						ClientName:     "claude-code",
						ClientVersion:  "1.2.3",
						RemoteAddr:     "127.0.0.1:54321",
						Connected:      true,
						ConnectedAt:    now,
						LastActivityAt: now,
						CallsByTool:    map[string]int{"get_logs": 4, "follow_logs": 1},
						AppsRead:       []string{"api"},
						OpenFollows:    1,
					},
				},
				Activity: []contracts.AgentActivityDTO{
					{
						TokenID:        "tok12345",
						TokenName:      "ci-bot",
						Calls:          5,
						Entries:        120,
						Apps:           []string{"api"},
						LastActivityAt: now,
					},
				},
			})

		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/v1/agent-sessions/"):
			disconnectedSessionID = strings.TrimPrefix(r.URL.Path, "/api/v1/agent-sessions/")
			w.WriteHeader(http.StatusNoContent)

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer daemonSrv.Close()

	// Disconnected desktop app must fail cleanly for all agent bindings.
	disconnected := NewDesktopApp()
	if _, err := disconnected.SetAgentLogAccess("api", true); err == nil {
		t.Fatal("expected error when disconnected on SetAgentLogAccess")
	}
	if _, err := disconnected.ListAgentTokens(); err == nil {
		t.Fatal("expected error when disconnected on ListAgentTokens")
	}
	if _, err := disconnected.CreateAgentToken(contracts.CreateAgentTokenRequest{Name: "bot", Apps: []string{"*"}}); err == nil {
		t.Fatal("expected error when disconnected on CreateAgentToken")
	}
	if err := disconnected.RevokeAgentToken("tok12345"); err == nil {
		t.Fatal("expected error when disconnected on RevokeAgentToken")
	}
	if _, err := disconnected.ListAgentSessions(); err == nil {
		t.Fatal("expected error when disconnected on ListAgentSessions")
	}
	if err := disconnected.DisconnectAgentSession("sess-1"); err == nil {
		t.Fatal("expected error when disconnected on DisconnectAgentSession")
	}

	dataDir := t.TempDir()
	adminAddr := strings.TrimPrefix(daemonSrv.URL, "http://")
	if err := os.WriteFile(filepath.Join(dataDir, "config.json"), []byte(`{"admin_addr":"`+adminAddr+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "admin.token"), []byte(adminToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	app := NewDesktopApp()
	if conn := app.Reconnect(dataDir, ""); !conn.Connected {
		t.Fatalf("expected desktop app to connect, got %+v", conn)
	}

	enabledApp, err := app.SetAgentLogAccess("api", true)
	if err != nil || !enabledApp.AgentLogAccess {
		t.Fatalf("expected agent_log_access=true, got %+v err=%v", enabledApp, err)
	}
	disabledApp, err := app.SetAgentLogAccess("api", false)
	if err != nil || disabledApp.AgentLogAccess {
		t.Fatalf("expected agent_log_access=false, got %+v err=%v", disabledApp, err)
	}
	if _, err := app.SetAgentLogAccess("missing", true); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not found error for missing app, got %v", err)
	}

	tokens, err := app.ListAgentTokens()
	if err != nil || tokens.Total != 1 || tokens.Items[0].ID != "tok12345" {
		t.Fatalf("unexpected ListAgentTokens: %+v err=%v", tokens, err)
	}

	created, err := app.CreateAgentToken(contracts.CreateAgentTokenRequest{
		Name:          "all-reader",
		Apps:          []string{"*"},
		ExpiresInDays: 30,
	})
	if err != nil || !created.Token.AllApps || created.Token.Name != "all-reader" || !strings.HasPrefix(created.Plaintext, "orbx_agt_") {
		t.Fatalf("unexpected CreateAgentToken: %+v err=%v", created, err)
	}

	if err := app.RevokeAgentToken("tok99999"); err != nil {
		t.Fatalf("RevokeAgentToken failed: %v", err)
	}
	if revokedTokenID != "tok99999" {
		t.Fatalf("expected revoked token ID tok99999, got %q", revokedTokenID)
	}

	sessions, err := app.ListAgentSessions()
	if err != nil || !sessions.MCPEnabled || sessions.ConnectedCount != 1 || len(sessions.Items) != 1 || len(sessions.Activity) != 1 {
		t.Fatalf("unexpected ListAgentSessions: %+v err=%v", sessions, err)
	}
	if sessions.Items[0].ClientName != "claude-code" || sessions.Items[0].OpenFollows != 1 {
		t.Fatalf("unexpected session item: %+v", sessions.Items[0])
	}

	if err := app.DisconnectAgentSession("sess-1"); err != nil {
		t.Fatalf("DisconnectAgentSession failed: %v", err)
	}
	if disconnectedSessionID != "sess-1" {
		t.Fatalf("expected disconnected session ID sess-1, got %q", disconnectedSessionID)
	}
}
