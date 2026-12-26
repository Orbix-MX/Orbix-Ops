package api_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite"
	"github.com/orbix-deploy/orbix-deploy/internal/api"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
	"github.com/orbix-deploy/orbix-deploy/pkg/client"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

type apiNginxManager struct{ probeErr error }

func (f *apiNginxManager) Probe(context.Context, core.NginxSettings) (core.NginxProbeResult, error) {
	return core.NginxProbeResult{CertbotFound: true, WildcardReadable: true}, f.probeErr
}
func (*apiNginxManager) EnsureSite(context.Context, string, core.NginxSettings) error { return nil }
func (*apiNginxManager) RemoveSite(context.Context, string) error                     { return nil }
func (*apiNginxManager) Reconcile(context.Context, []string, core.NginxSettings) (map[string]error, error) {
	return nil, nil
}
func (*apiNginxManager) Status(context.Context) core.NginxBridgeStatus {
	return core.NginxBridgeStatus{Supported: true, BridgeInstalled: true, ManagedSites: []string{}}
}

func setupNginxAPITest(t *testing.T, fake *apiNginxManager) (*httptest.Server, *sqlite.Store, *client.Client) {
	t.Helper()
	db, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "orbix.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store := sqlite.NewStore(db)
	apps := service.NewApplicationService(store, store, nil)
	network := service.NewNetworkService(service.NetworkServiceConfig{Apps: apps, Repo: store, Nginx: fake, GOOS: "linux", Audit: store, NginxAllowedCertDirs: []string{t.TempDir()}})
	server := httptest.NewServer(api.NewAdminServer(api.AdminServerDeps{AdminToken: "nginx-test-token", Apps: apps, Network: network}).Handler())
	t.Cleanup(server.Close)
	return server, store, client.New(server.URL, "nginx-test-token")
}

func requireNginxAPIStatus(t *testing.T, err error, want int) {
	t.Helper()
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != want {
		t.Fatalf("expected HTTP %d, got %v", want, err)
	}
}

func TestNginxAPIActivationAndStatus(t *testing.T) {
	_, store, cli := setupNginxAPITest(t, &apiNginxManager{})
	ctx := context.Background()
	view, err := cli.SetupNginx(ctx, contracts.NginxSetupRequest{Enabled: true, TLSMode: "certbot", CertbotEmail: "ops@example.com"})
	if err != nil || !view.Enabled || !view.CertbotFound {
		t.Fatalf("setup=%+v err=%v", view, err)
	}
	status, err := cli.ProxyStatus(ctx)
	if err != nil || !status.Nginx.Enabled || status.Nginx.TLSMode != "certbot" || status.Nginx.ManagedSites == nil {
		t.Fatalf("status=%+v err=%v", status, err)
	}
	if value, err := store.GetSystemSetting(ctx, "nginx_enabled"); err != nil || value != "true" {
		t.Fatalf("persisted enabled=%q err=%v", value, err)
	}
}

func TestNginxAPIProbeFailureDoesNotPersist(t *testing.T) {
	_, store, cli := setupNginxAPITest(t, &apiNginxManager{probeErr: errors.New("helper did not respond within 10s")})
	_, err := cli.SetupNginx(context.Background(), contracts.NginxSetupRequest{Enabled: true, TLSMode: "none"})
	requireNginxAPIStatus(t, err, http.StatusConflict)
	if !strings.Contains(err.Error(), "helper did not respond") {
		t.Fatal(err)
	}
	for _, key := range []string{"nginx_enabled", "nginx_tls_mode", "nginx_certbot_email", "nginx_wildcard_cert_path", "nginx_wildcard_key_path"} {
		if _, err := store.GetSystemSetting(context.Background(), key); err == nil {
			t.Fatalf("failed probe persisted %s", key)
		}
	}
}

func TestNginxAPIRejectsInvalidWildcard(t *testing.T) {
	_, _, cli := setupNginxAPITest(t, &apiNginxManager{})
	for _, cert := range []string{filepath.Join(t.TempDir(), "outside.pem"), "../cert.pem"} {
		_, err := cli.SetupNginx(context.Background(), contracts.NginxSetupRequest{Enabled: true, TLSMode: "wildcard", WildcardCertPath: cert, WildcardKeyPath: cert})
		requireNginxAPIStatus(t, err, http.StatusBadRequest)
	}
}

func TestNginxAPIDisableListsDomains(t *testing.T) {
	_, _, cli := setupNginxAPITest(t, &apiNginxManager{})
	ctx := context.Background()
	if _, err := cli.SetupNginx(ctx, contracts.NginxSetupRequest{Enabled: true, TLSMode: "none"}); err != nil {
		t.Fatal(err)
	}
	app, err := cli.CreateApp(ctx, contracts.CreateApplicationRequest{Name: "nginx-api", RepoURL: "https://example.com/app.git", RuntimeType: "python"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cli.AddDomain(ctx, contracts.AddDomainRequest{App: app.ID, Hostname: "api.example.com", ExposeMode: "nginx_https"}); err != nil {
		t.Fatal(err)
	}
	_, err = cli.SetupNginx(ctx, contracts.NginxSetupRequest{Enabled: false})
	requireNginxAPIStatus(t, err, http.StatusConflict)
	if !strings.Contains(err.Error(), "api.example.com") {
		t.Fatal(err)
	}
	if err := cli.RemoveDomain(ctx, "api.example.com"); err != nil {
		t.Fatal(err)
	}
	if view, err := cli.SetupNginx(ctx, contracts.NginxSetupRequest{}); err != nil || view.Enabled {
		t.Fatalf("disable=%+v err=%v", view, err)
	}
}

func TestNginxAPIRequiresBearer(t *testing.T) {
	server, _, _ := setupNginxAPITest(t, &apiNginxManager{})
	for _, path := range []string{"/api/v1/proxy/status", "/api/v1/proxy/nginx/setup"} {
		method := http.MethodGet
		if strings.HasSuffix(path, "setup") {
			method = http.MethodPost
		}
		req, err := http.NewRequest(method, server.URL+path, strings.NewReader(`{"enabled":true,"tls_mode":"none"}`))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s: got %d", path, resp.StatusCode)
		}
	}
}
