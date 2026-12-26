package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/dns/cloudflare"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/dns/godaddy"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/secrets"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

type fakeNginxManager struct {
	onReconcile                                  func()
	reconcileStarted                             chan struct{}
	reconcileRelease                             <-chan struct{}
	probe                                        core.NginxProbeResult
	probeErr, ensureErr, removeErr, reconcileErr error
	failures                                     map[string]error
	probeCalls, reconcileCalls                   int
	ensured, removed, reconciled                 []string
	settings                                     core.NginxSettings
}

func (f *fakeNginxManager) Probe(_ context.Context, settings core.NginxSettings) (core.NginxProbeResult, error) {
	f.probeCalls++
	f.settings = settings
	return f.probe, f.probeErr
}
func (f *fakeNginxManager) EnsureSite(_ context.Context, host string, settings core.NginxSettings) error {
	f.ensured = append(f.ensured, host)
	f.settings = settings
	return f.ensureErr
}
func (f *fakeNginxManager) RemoveSite(_ context.Context, host string) error {
	f.removed = append(f.removed, host)
	return f.removeErr
}
func (f *fakeNginxManager) Reconcile(_ context.Context, hosts []string, settings core.NginxSettings) (map[string]error, error) {
	if f.onReconcile != nil {
		f.onReconcile()
	}
	if f.reconcileStarted != nil {
		f.reconcileStarted <- struct{}{}
	}
	if f.reconcileRelease != nil {
		<-f.reconcileRelease
	}
	f.reconcileCalls++
	f.reconciled = hosts
	f.settings = settings
	return f.failures, f.reconcileErr
}
func (f *fakeNginxManager) Status(context.Context) core.NginxBridgeStatus {
	return core.NginxBridgeStatus{Supported: true, BridgeInstalled: true}
}

func nginxFixture(t *testing.T) (*NetworkService, *sqlite.Store, *fakeNginxManager, core.Application) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store := sqlite.NewStore(db)
	apps := NewApplicationService(store, store, nil)
	app, err := apps.Create(ctx, "test", core.Application{Name: "nginx-app", IsDraft: true})
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeNginxManager{probe: core.NginxProbeResult{CertbotFound: true, WildcardReadable: true, NginxVersion: "nginx/1.24"}, reconcileStarted: make(chan struct{}, 5)}
	svc := NewNetworkService(NetworkServiceConfig{Apps: apps, Repo: store, Audit: store, Nginx: fake, GOOS: "linux", NginxAllowedCertDirs: []string{t.TempDir()}})
	return svc, store, fake, app
}

func enableNginx(t *testing.T, svc *NetworkService) {
	t.Helper()
	if _, err := svc.SetupNginx(context.Background(), "test", NginxSetupRequest{Enabled: true, TLSMode: "none"}); err != nil {
		t.Fatal(err)
	}
}

func TestSetupNginxProbePersistence(t *testing.T) {
	for _, tc := range []struct {
		name     string
		probeErr error
		certbot  bool
		mode     string
		wantErr  bool
	}{
		{"ok", nil, true, "none", false},
		{"probe_failure", errors.New("helper did not respond"), true, "none", true},
		{"certbot_missing", nil, false, "certbot", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, store, fake, _ := nginxFixture(t)
			fake.probeErr = tc.probeErr
			fake.probe.CertbotFound = tc.certbot
			view, err := svc.SetupNginx(context.Background(), "test", NginxSetupRequest{Enabled: true, TLSMode: tc.mode, CertbotEmail: "ops@example.com"})
			if tc.wantErr {
				if !errors.Is(err, core.ErrConflict) {
					t.Fatalf("expected conflict, got %v", err)
				}
				for _, key := range []string{settingNginxEnabled, settingNginxTLSMode, settingNginxEmail, settingNginxCert, settingNginxKey} {
					if value, readErr := store.GetSystemSetting(context.Background(), key); readErr == nil {
						t.Fatalf("probe failure persisted %s=%s", key, value)
					}
				}
				return
			}
			if err != nil || !view.Enabled || !view.BridgeInstalled {
				t.Fatalf("view=%+v err=%v", view, err)
			}
			// A new service instance must observe the persisted runtime settings.
			restarted := NewNetworkService(NetworkServiceConfig{Repo: store, Nginx: fake, GOOS: "linux"})
			if !restarted.GetProxyStatus(context.Background()).Nginx.Enabled {
				t.Fatal("enabled setting did not survive service restart")
			}
		})
	}
}

func TestSetupNginxValidation(t *testing.T) {
	for _, name := range []string{"unknown_tls", "bad_email", "outside_root", "traversal", "relative", "non_linux", "nil_manager", "wildcard_unreadable"} {
		t.Run(name, func(t *testing.T) {
			svc, _, fake, _ := nginxFixture(t)
			req := NginxSetupRequest{Enabled: true, TLSMode: "none"}
			want := core.ErrValidation
			switch name {
			case "unknown_tls":
				req.TLSMode = "bogus"
			case "bad_email":
				req.TLSMode = "certbot"
				req.CertbotEmail = "not-email"
			case "outside_root", "traversal", "relative", "wildcard_unreadable":
				req.TLSMode = "wildcard"
				req.WildcardCertPath = filepath.Join(svc.nginxAllowedCertDirs[0], "fullchain.pem")
				req.WildcardKeyPath = filepath.Join(svc.nginxAllowedCertDirs[0], "privkey.pem")
				if name == "outside_root" {
					req.WildcardCertPath = filepath.Join(t.TempDir(), "cert.pem")
				}
				if name == "traversal" {
					req.WildcardCertPath = svc.nginxAllowedCertDirs[0] + string(filepath.Separator) + "child/../cert.pem"
				}
				if name == "relative" {
					req.WildcardCertPath = "cert.pem"
				}
				if name == "wildcard_unreadable" {
					fake.probe.WildcardReadable = false
					want = core.ErrConflict
				}
			case "non_linux":
				svc.goos = "windows"
				want = core.ErrConflict
			case "nil_manager":
				svc.nginxMgr = nil
				want = core.ErrConflict
			}
			if _, err := svc.SetupNginx(context.Background(), "test", req); !errors.Is(err, want) {
				t.Fatalf("expected %v, got %v", want, err)
			}
			if svc.loadNginxSettings(context.Background()).Enabled {
				t.Fatal("invalid setup enabled nginx")
			}
		})
	}
}

func TestNginxDomainLifecycle(t *testing.T) {
	for _, name := range []string{"disabled", "collision", "generic_failure", "nginx_test_conflict", "success"} {
		t.Run(name, func(t *testing.T) {
			svc, store, fake, app := nginxFixture(t)
			ctx := context.Background()
			if name != "disabled" {
				enableNginx(t, svc)
			}
			switch name {
			case "collision":
				fake.ensureErr = fmt.Errorf("%w: hostname app.example.com is already served by an existing Nginx site (/etc/nginx/sites-enabled/foo)", core.ErrNginxSiteConflict)
			case "generic_failure":
				fake.ensureErr = errors.New("certbot failed")
			case "nginx_test_conflict":
				fake.ensureErr = fmt.Errorf("%w: nginx -t failed", core.ErrConflict)
			}
			domain, err := svc.AddDomainWithMode(ctx, "test", app.ID, "app.example.com", core.ExposeNginxHTTPS)
			if name == "disabled" || name == "collision" {
				if !errors.Is(err, core.ErrConflict) {
					t.Fatalf("expected conflict, got %v", err)
				}
				if _, err := store.GetApplicationDomainByHostname(ctx, "app.example.com"); !errors.Is(err, core.ErrNotFound) {
					t.Fatalf("domain persisted: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if fake.ensureErr != nil && (domain.TunnelRouteStatus != core.TunnelRouteError || domain.LastError == "" || domain.TLSVerified) {
				t.Fatalf("failed domain not retained for retry: %+v", domain)
			}
			if fake.ensureErr == nil && (domain.TunnelRouteStatus != core.TunnelRouteActive || domain.TLSVerified) {
				t.Fatalf("HTTP-only domain status: %+v", domain)
			}
			if _, err := store.GetApplicationDomainByHostname(ctx, domain.Hostname); err != nil {
				t.Fatal(err)
			}
			fake.removeErr = errors.New("reload failed")
			if err := svc.RemoveDomain(ctx, "test", domain.Hostname); err == nil {
				t.Fatal("remove error was ignored")
			}
			if _, err := store.GetApplicationDomainByHostname(ctx, domain.Hostname); err != nil {
				t.Fatal("failed removal lost domain")
			}
			fake.removeErr = nil
			if err := svc.RemoveDomain(ctx, "test", domain.Hostname); err != nil {
				t.Fatal(err)
			}
			if _, err := store.GetApplicationDomainByHostname(ctx, domain.Hostname); !errors.Is(err, core.ErrNotFound) {
				t.Fatalf("domain still present: %v", err)
			}
			if len(fake.removed) != 2 {
				t.Fatalf("RemoveSite calls=%v", fake.removed)
			}
		})
	}
}

func TestSetupNginxDisableAndReconcile(t *testing.T) {
	svc, store, fake, app := nginxFixture(t)
	ctx := context.Background()
	enableNginx(t, svc)
	for _, host := range []string{"b.example.com", "a.example.com"} {
		if _, err := svc.AddDomainWithMode(ctx, "test", app.ID, host, core.ExposeNginxHTTPS); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.SetupNginx(ctx, "test", NginxSetupRequest{TLSMode: "none"}); !errors.Is(err, core.ErrConflict) || !strings.Contains(err.Error(), "a.example.com, b.example.com") {
		t.Fatalf("disable should list domains: %v", err)
	}
	fake.failures = map[string]error{"a.example.com": errors.New("certificate issuance failed")}
	view, err := svc.SetupNginx(ctx, "test", NginxSetupRequest{Enabled: true, TLSMode: "certbot", CertbotEmail: "ops@example.com"})
	if err != nil || !view.Enabled {
		t.Fatalf("view=%+v reconcile=%d err=%v", view, fake.reconcileCalls, err)
	}
	select {
	case <-fake.reconcileStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("reconcile did not start")
	}
	svc.nginxMu.Lock()
	svc.nginxMu.Unlock()
	if fake.reconcileCalls != 1 {
		t.Fatalf("reconcile calls=%d", fake.reconcileCalls)
	}
	domain, _ := store.GetApplicationDomainByHostname(ctx, "a.example.com")
	if domain.LastError != "certificate issuance failed" || domain.TunnelRouteStatus != core.TunnelRouteError {
		t.Fatalf("missing per-domain failure: %+v", domain)
	}
	other, _ := store.GetApplicationDomainByHostname(ctx, "b.example.com")
	if other.LastError != "" || !other.TLSVerified {
		t.Fatalf("successful domain status: %+v", other)
	}
	fake.failures = nil
	if err := svc.ReconcileNginx(ctx); err != nil {
		t.Fatal(err)
	}
	domain, _ = store.GetApplicationDomainByHostname(ctx, "a.example.com")
	if domain.LastError != "" || !domain.TLSVerified {
		t.Fatalf("retry did not clear failure: %+v", domain)
	}
	if fake.reconcileCalls != 2 || strings.Join(fake.reconciled, ",") != "a.example.com,b.example.com" {
		t.Fatalf("reconcile=%v", fake.reconciled)
	}
}

func TestNginxExcludedFromTunnelIngress(t *testing.T) {
	svc, _, _, app := nginxFixture(t)
	ctx := context.Background()
	enableNginx(t, svc)
	if _, err := svc.AddDomainWithMode(ctx, "test", app.ID, "nginx.example.com", core.ExposeNginxHTTPS); err != nil {
		t.Fatal(err)
	}
	var ingress []cloudflare.IngressRule
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Config struct {
				Ingress []cloudflare.IngressRule `json:"ingress"`
			} `json:"config"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		ingress = body.Config.Ingress
		_, _ = w.Write([]byte(`{"success":true,"result":{}}`))
	}))
	defer server.Close()
	if err := svc.syncTunnelIngress(ctx, cloudflare.NewClientWithBaseURL(server.URL, "token"), "account", "tunnel"); err != nil {
		t.Fatal(err)
	}
	if len(ingress) != 1 || ingress[0].Hostname != "" || ingress[0].Service != "http_status:404" {
		t.Fatalf("nginx leaked to ingress: %+v", ingress)
	}
}

func TestSetupNginxDisablePreservesTLSWithoutValidatingRequest(t *testing.T) {
	svc, _, _, _ := nginxFixture(t)
	ctx := context.Background()
	if _, err := svc.SetupNginx(ctx, "test", NginxSetupRequest{Enabled: true, TLSMode: "wildcard",
		WildcardCertPath: filepath.Join(svc.nginxAllowedCertDirs[0], "cert.pem"), WildcardKeyPath: filepath.Join(svc.nginxAllowedCertDirs[0], "key.pem")}); err != nil {
		t.Fatal(err)
	}
	previous := svc.loadNginxSettings(ctx)
	view, err := svc.SetupNginx(ctx, "test", NginxSetupRequest{Enabled: false, TLSMode: "invalid", WildcardKeyPath: "../invalid"})
	if err != nil || view.Enabled || view.TLSMode != core.NginxTLSWildcard {
		t.Fatalf("view=%+v err=%v", view, err)
	}
	previous.Enabled = false
	if actual := svc.loadNginxSettings(ctx); actual != previous {
		t.Fatalf("disable changed TLS: %+v", actual)
	}
}

func TestSetupNginxReturnsBeforeReconcileAndEventuallyPersistsErrors(t *testing.T) {
	svc, store, fake, app := nginxFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	enableNginx(t, svc)
	if _, err := svc.AddDomainWithMode(ctx, "test", app.ID, "slow.example.com", core.ExposeNginxHTTPS); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	fake.reconcileRelease = release
	fake.failures = map[string]error{"slow.example.com": errors.New("slow certificate failed")}
	returned := make(chan error, 1)
	go func() {
		_, err := svc.SetupNginx(ctx, "test", NginxSetupRequest{Enabled: true, TLSMode: "certbot", CertbotEmail: "ops@example.com"})
		returned <- err
	}()
	select {
	case err := <-returned:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("setup blocked on reconcile")
	}
	cancel() // The HTTP request may end while the background job still runs.
	select {
	case <-fake.reconcileStarted:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("reconcile did not start")
	}
	statusReturned := make(chan ProxyStatusView, 1)
	go func() { statusReturned <- svc.GetProxyStatus(context.Background()) }()
	select {
	case status := <-statusReturned:
		if !status.Nginx.Enabled || status.Nginx.TLSMode != core.NginxTLSCertbot {
			t.Errorf("unexpected status during reconcile: %+v", status)
		}
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("proxy status blocked on reconcile")
	}
	close(release)
	svc.nginxMu.Lock()
	svc.nginxMu.Unlock()
	domain, err := store.GetApplicationDomainByHostname(context.Background(), "slow.example.com")
	if err != nil || domain.LastError != "slow certificate failed" || domain.TunnelRouteStatus != core.TunnelRouteError {
		t.Fatalf("domain=%+v err=%v", domain, err)
	}
}

func TestNginxGoDaddyCollisionPreservesDNSAndRemovalCleansDNS(t *testing.T) {
	for _, tc := range []struct{ collision, existing bool }{{false, false}, {true, false}, {true, true}} {
		t.Run(fmt.Sprintf("collision=%v/existing=%v", tc.collision, tc.existing), func(t *testing.T) {
			svc, store, fake, app := nginxFixture(t)
			ctx := context.Background()
			secretManager, err := secrets.NewManager(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			svc.envSvc = NewEnvService(svc.apps, store, secretManager, store, nil)
			if err := svc.envSvc.SetSystemSecret(ctx, "test", secretGoDaddyKey, "godaddy", "test-key"); err != nil {
				t.Fatal(err)
			}
			if err := svc.envSvc.SetSystemSecret(ctx, "test", secretGoDaddySecret, "godaddy", "test-secret"); err != nil {
				t.Fatal(err)
			}
			if err := store.UpsertSystemSetting(ctx, settingDirectPublicIP, "203.0.113.1", "2026-01-01T00:00:00Z"); err != nil {
				t.Fatal(err)
			}
			var created, deleted bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/v1/domains/example.com":
					_, _ = w.Write([]byte(`{"domain":"example.com","status":"ACTIVE"}`))
				case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/records/A/app"):
					if tc.existing {
						_, _ = w.Write([]byte(`[{"data":"203.0.113.1","name":"app","type":"A"}]`))
					} else {
						_, _ = w.Write([]byte(`[]`))
					}
				case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/records/A/app"):
					created = true
					w.WriteHeader(http.StatusOK)
				case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/records/A/app"):
					deleted = true
					w.WriteHeader(http.StatusNoContent)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			svc.gdFactory = func(key, secret string) *godaddy.Client {
				return godaddy.NewClientWithBaseURL(server.URL+"/v1", key, secret)
			}
			enableNginx(t, svc)
			if tc.collision {
				fake.ensureErr = fmt.Errorf("%w: existing user site", core.ErrNginxSiteConflict)
			}
			domain, err := svc.AddDomainWithMode(ctx, "test", app.ID, "app.example.com", core.ExposeNginxHTTPS)
			if tc.collision {
				if !errors.Is(err, core.ErrNginxSiteConflict) {
					t.Fatalf("expected collision, got %v", err)
				}
			} else {
				if err != nil || domain.DNSProvider != "godaddy" {
					t.Fatalf("domain=%+v err=%v", domain, err)
				}
				if err := svc.RemoveDomain(ctx, "test", domain.Hostname); err != nil {
					t.Fatal(err)
				}
				if len(fake.removed) != 1 {
					t.Fatal("RemoveSite not called")
				}
			}
			if created == tc.existing || deleted == tc.collision {
				t.Fatalf("DNS created=%v deleted=%v", created, deleted)
			}
			if _, err := store.GetApplicationDomainByHostname(ctx, "app.example.com"); !errors.Is(err, core.ErrNotFound) {
				t.Fatalf("domain remains: %v", err)
			}
		})
	}
}

func TestNginxReconcilePersistsTimeoutError(t *testing.T) {
	svc, store, fake, app := nginxFixture(t)
	enableNginx(t, svc)
	if _, err := svc.AddDomainWithMode(context.Background(), "test", app.ID, "timeout.example.com", core.ExposeNginxHTTPS); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fake.onReconcile = cancel
	fake.reconcileErr = context.DeadlineExceeded
	if err := svc.ReconcileNginx(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected timeout, got %v", err)
	}
	domain, err := store.GetApplicationDomainByHostname(context.Background(), "timeout.example.com")
	if err != nil || domain.LastError != context.DeadlineExceeded.Error() || domain.TunnelRouteStatus != core.TunnelRouteError {
		t.Fatalf("timeout error not persisted: domain=%+v err=%v", domain, err)
	}
}
