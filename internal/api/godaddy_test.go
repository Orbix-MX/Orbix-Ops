package api_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/dns/godaddy"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/process"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/secrets"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite"
	"github.com/orbix-deploy/orbix-deploy/internal/api"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
	"github.com/orbix-deploy/orbix-deploy/pkg/client"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

func TestGoDaddyAndDirectHTTPSDomainLifecycle(t *testing.T) {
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

	// Real HTTP test server mimicking GoDaddy DNS API v1.
	var (
		mu       sync.Mutex
		records  = map[string][]godaddy.DNSRecord{}
		deletedA bool
	)
	gdSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "sso-key gd-key:gd-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"UNABLE_TO_AUTHENTICATE","message":"bad key"}`))
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/domains":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"domain": "example.com", "status": "ACTIVE"}})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/domains/example.com":
			_ = json.NewEncoder(w).Encode(map[string]any{"domain": "example.com", "status": "ACTIVE"})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/domains/example.com/records/A/api":
			_ = json.NewEncoder(w).Encode(records["api"])
		case r.Method == http.MethodPut && r.URL.Path == "/v1/domains/example.com/records/A/api":
			var body []godaddy.DNSRecord
			_ = json.NewDecoder(r.Body).Decode(&body)
			records["api"] = body
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/domains/example.com/records/A/api":
			delete(records, "api")
			deletedA = true
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer gdSrv.Close()

	appSvc := service.NewApplicationService(store, store, logger)
	sysSvc := service.NewSystemService(store, tmpDir, "127.0.0.1:9090")
	envSvc := service.NewEnvService(appSvc, store, secretMgr, store, logger)
	netSvc := service.NewNetworkService(service.NetworkServiceConfig{
		Apps:        appSvc,
		EnvService:  envSvc,
		Repo:        store,
		ProcManager: procMgr,
		GDFactory: func(apiKey, apiSecret string) *godaddy.Client {
			return godaddy.NewClientWithBaseURL(gdSrv.URL+"/v1", apiKey, apiSecret)
		},
		Audit:  store,
		Logger: logger,
	})

	const adminToken = "godaddy-admin-token"
	adminSrv := httptest.NewServer(api.NewAdminServer(api.AdminServerDeps{
		AdminToken: adminToken,
		Apps:       appSvc,
		System:     sysSvc,
		Env:        envSvc,
		Network:    netSvc,
		Logs:       logMgr,
		Logger:     logger,
	}).Handler())
	defer adminSrv.Close()

	cli := client.New(adminSrv.URL, adminToken, client.WithClientName("godaddy-test"))

	app, err := cli.CreateApp(ctx, contracts.CreateApplicationRequest{
		Name:        "agent-direct",
		RepoURL:     "https://github.com/example/agent",
		Branch:      "main",
		RuntimeType: "python",
	})
	if err != nil {
		t.Fatalf("create app: %v", err)
	}

	// 1. Configure Public IP only (no GoDaddy API keys yet -> manual DNS mode).
	st1, err := cli.SetupGoDaddy(ctx, contracts.GoDaddySetupRequest{
		PublicIP: "203.0.113.55",
	})
	if err != nil {
		t.Fatalf("setup public ip only: %v", err)
	}
	if st1.APIConfigured || st1.PublicIP != "203.0.113.55" {
		t.Fatalf("unexpected manual godaddy status: %+v", st1)
	}

	// 2. Attach Direct HTTPS domain without GoDaddy API keys -> manual A record instructions.
	domManual, err := cli.AddDomain(ctx, contracts.AddDomainRequest{
		App:        app.Name,
		Hostname:   "manual.example.com",
		ExposeMode: "direct_https",
	})
	if err != nil {
		t.Fatalf("add direct_https manual domain: %v", err)
	}
	if domManual.ExposeMode != "direct_https" || domManual.DNSProvider != "manual" || domManual.PublicIP != "203.0.113.55" {
		t.Fatalf("unexpected manual domain DTO: %+v", domManual)
	}

	// 3. Configure real GoDaddy API credentials and verify via API.
	st2, err := cli.SetupGoDaddy(ctx, contracts.GoDaddySetupRequest{
		APIKey:    "gd-key",
		APISecret: "gd-secret",
		PublicIP:  "203.0.113.55",
	})
	if err != nil {
		t.Fatalf("setup godaddy api: %v", err)
	}
	if !st2.APIConfigured || st2.PublicIP != "203.0.113.55" {
		t.Fatalf("expected api_configured=true, got %+v", st2)
	}

	// 4. Attach Direct HTTPS domain WITH GoDaddy API -> automatically creates A record!
	domGD, err := cli.AddDomain(ctx, contracts.AddDomainRequest{
		App:        app.Name,
		Hostname:   "api.example.com",
		ExposeMode: "direct_https",
	})
	if err != nil {
		t.Fatalf("add godaddy direct_https domain: %v", err)
	}
	if domGD.ExposeMode != "direct_https" || domGD.DNSProvider != "godaddy" || domGD.PublicIP != "203.0.113.55" {
		t.Fatalf("unexpected godaddy domain DTO: %+v", domGD)
	}
	if domGD.CloudflareZoneID != "example.com" || domGD.CloudflareRecordID != "api" {
		t.Fatalf("expected managed godaddy zone/record refs, got zone=%q rec=%q", domGD.CloudflareZoneID, domGD.CloudflareRecordID)
	}

	mu.Lock()
	gotRecs := records["api"]
	mu.Unlock()
	if len(gotRecs) != 1 || gotRecs[0].Data != "203.0.113.55" {
		t.Fatalf("expected GoDaddy A record pointing to 203.0.113.55, got %+v", gotRecs)
	}

	// 5. Invalid expose_mode is rejected with 400.
	if _, err := cli.AddDomain(ctx, contracts.AddDomainRequest{
		App:        app.Name,
		Hostname:   "bad.example.com",
		ExposeMode: "invalid_mode",
	}); err == nil || !strings.Contains(err.Error(), "validation_error") {
		t.Fatalf("expected validation_error for invalid expose_mode, got %v", err)
	}

	// 6. Remove GoDaddy-managed domain -> deletes A record at GoDaddy + DB record.
	if err := cli.RemoveDomain(ctx, "api.example.com"); err != nil {
		t.Fatalf("remove godaddy domain: %v", err)
	}
	mu.Lock()
	wasDeleted := deletedA
	mu.Unlock()
	if !wasDeleted {
		t.Fatalf("expected GoDaddy managed A record to be deleted on RemoveDomain")
	}

	// 7. Verify remaining list only has manual.example.com.
	list, err := cli.ListDomains(ctx, app.Name)
	if err != nil || list.Total != 1 || list.Items[0].Hostname != "manual.example.com" {
		t.Fatalf("unexpected remaining domains: %+v err=%v", list, err)
	}
}
