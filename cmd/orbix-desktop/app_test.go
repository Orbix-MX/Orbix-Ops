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
