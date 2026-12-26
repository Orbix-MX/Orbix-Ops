package nginx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

// Keep the consumer port checked without importing the service layer.
var _ interface {
	Probe(context.Context, core.NginxSettings) (core.NginxProbeResult, error)
	EnsureSite(context.Context, string, core.NginxSettings) error
	RemoveSite(context.Context, string) error
	Reconcile(context.Context, []string, core.NginxSettings) (map[string]error, error)
	Status(context.Context) core.NginxBridgeStatus
} = (*Manager)(nil)

type transportFunc func(context.Context, request) (response, error)

func (f transportFunc) Exchange(ctx context.Context, req request) (response, error) {
	return f(ctx, req)
}

func testManager(t *testing.T) *Manager {
	t.Helper()
	base := t.TempDir()
	cfg := Config{GOOS: "linux", SitesDir: filepath.Join(base, "sites"), AcmeWebroot: "/var/lib/orbix/nginx/acme", UpstreamAddr: "127.0.0.1:20180", TriggerFile: filepath.Join(base, "trigger"), StatusFile: filepath.Join(base, "status"), AllowedCertDirs: []string{"/etc/letsencrypt/live", "/etc/ssl/orbix"}, ProbeTimeout: time.Second, ApplyTimeout: time.Second, CertTimeout: time.Second}
	if err := os.Mkdir(cfg.SitesDir, 0o750); err != nil {
		t.Fatal(err)
	}
	return New(cfg, nil)
}

func writeJSON(t *testing.T, filename string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err = atomicWrite(filename, data); err != nil {
		t.Fatal(err)
	}
}

func TestRenderModesAndInvariants(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings core.NginxSettings
		cert     certificate
		tls      bool
	}{
		{"none", core.NginxSettings{TLSMode: core.NginxTLSNone}, certificate{}, false},
		{"wildcard", core.NginxSettings{TLSMode: core.NginxTLSWildcard, WildcardCertPath: "/etc/ssl/orbix/fullchain.pem", WildcardKeyPath: "/etc/ssl/orbix/privkey.pem"}, certificate{}, true},
		{"certbot_http", core.NginxSettings{TLSMode: core.NginxTLSCertbot, CertbotEmail: "ops@example.com"}, certificate{}, false},
		{"certbot_https", core.NginxSettings{TLSMode: core.NginxTLSCertbot, CertbotEmail: "ops@example.com"}, certificate{"/etc/letsencrypt/live/app.example.com/fullchain.pem", "/etc/letsencrypt/live/app.example.com/privkey.pem"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := testManager(t)
			data, err := m.render("APP.Example.COM.", tc.settings, tc.cert)
			if err != nil {
				t.Fatal(err)
			}
			text := string(data)
			allowed := map[string]bool{}
			for _, name := range strings.Fields("server listen server_name location root return proxy_pass proxy_http_version proxy_set_header proxy_buffering proxy_request_buffering proxy_read_timeout proxy_send_timeout client_max_body_size ssl_certificate ssl_certificate_key ssl_protocols ssl_prefer_server_ciphers") {
				allowed[name] = true
			}
			servers, names := 0, 0
			for _, line := range strings.Split(text, "\n") {
				line = strings.TrimSpace(line)
				if line == "" || line == "}" || strings.HasPrefix(line, "#") {
					continue
				}
				fields := strings.Fields(line)
				if !allowed[fields[0]] {
					t.Errorf("directive outside allowlist: %s", line)
				}
				switch fields[0] {
				case "server":
					servers++
				case "server_name":
					names++
					if line != "server_name app.example.com;" {
						t.Errorf("unsafe hostname: %s", line)
					}
				case "listen":
					if line != "listen 80;" && line != "listen [::]:80;" && line != "listen 443 ssl;" && line != "listen [::]:443 ssl;" {
						t.Errorf("unsafe listen: %s", line)
					}
				}
			}
			wantServers := 1
			if tc.tls {
				wantServers = 2
			}
			if servers != wantServers || names != servers {
				t.Fatalf("servers=%d, names=%d", servers, names)
			}
			for _, required := range []string{"location ^~ /.well-known/acme-challenge/", "root /var/lib/orbix/nginx/acme;", "proxy_pass http://127.0.0.1:20180;", "proxy_set_header Connection $connection_upgrade_orbix;", "proxy_request_buffering off;", "proxy_read_timeout 3600s;"} {
				if !strings.Contains(text, required) {
					t.Errorf("missing %s", required)
				}
			}
			if strings.Contains(text, "return 301") != tc.tls || strings.Contains(text, "ssl_certificate ") != tc.tls {
				t.Fatal("incorrect TLS phase")
			}
			if strings.Contains(text, "default_server") || strings.Contains(text, "include ") {
				t.Fatal("unsafe template")
			}
		})
	}
}

func TestInvalidHostnamesNeverWrite(t *testing.T) {
	for _, host := range []string{"../x", "a;b", "app.example.com\n", "app.\nexample.com", "*.x.com", "localhost", "a.12", "a.c", "x/../app.example.com"} {
		t.Run(fmt.Sprintf("%q", host), func(t *testing.T) {
			m := testManager(t)
			m.transport = transportFunc(func(context.Context, request) (response, error) {
				t.Fatal("helper called for invalid hostname")
				return response{}, nil
			})
			if err := m.EnsureSite(context.Background(), host, core.NginxSettings{TLSMode: core.NginxTLSNone}); !errors.Is(err, core.ErrValidation) {
				t.Fatalf("got %v", err)
			}
			entries, _ := os.ReadDir(m.cfg.SitesDir)
			if len(entries) != 0 {
				t.Fatal("invalid input wrote a file")
			}
		})
	}
}

func TestWildcardPathsRejected(t *testing.T) {
	for _, certPath := range []string{"/etc/ssl/orbix/../orbix/cert.pem", "/etc/ssl/orbix-other/cert.pem", "/tmp/cert.pem", "../cert.pem", "/etc/ssl/orbix/cert.pem;include", "/etc/ssl/orbix/$bad"} {
		t.Run(certPath, func(t *testing.T) {
			m := testManager(t)
			err := m.EnsureSite(context.Background(), "app.example.com", core.NginxSettings{TLSMode: core.NginxTLSWildcard, WildcardCertPath: certPath, WildcardKeyPath: "/etc/ssl/orbix/key.pem"})
			if !errors.Is(err, core.ErrValidation) {
				t.Fatalf("got %v", err)
			}
			entries, _ := os.ReadDir(m.cfg.SitesDir)
			if len(entries) != 0 {
				t.Fatal("invalid certificate wrote a file")
			}
		})
	}
}

func TestEnsureRollback(t *testing.T) {
	for _, existed := range []bool{false, true} {
		for _, code := range []string{"nginx_test_failed", "conflict", "invalid"} {
			for _, reloaded := range []bool{false, true} {
				t.Run(fmt.Sprintf("previous=%t/%s/reloaded=%t", existed, code, reloaded), func(t *testing.T) {
					m := testManager(t)
					filename := filepath.Join(m.cfg.SitesDir, "app.example.com.conf")
					if existed {
						if err := os.WriteFile(filename, []byte("previous vhost"), 0o640); err != nil {
							t.Fatal(err)
						}
					}
					calls := 0
					message := "hostname app.example.com is already served by /etc/nginx/sites-enabled/legacy"
					m.transport = transportFunc(func(ctx context.Context, req request) (response, error) {
						calls++
						if calls > 1 {
							return response{OK: true, Status: "ok"}, nil
						}
						data, err := os.ReadFile(filename)
						if err != nil || !strings.Contains(string(data), "server_name app.example.com;") {
							t.Fatalf("vhost not visible atomically: %v", err)
						}
						if _, err = os.Stat(filename + ".tmp"); !os.IsNotExist(err) {
							t.Fatalf("temporary file remains: %v", err)
						}
						return response{Status: code, Error: message, Reloaded: reloaded}, nil
					})
					err := m.EnsureSite(context.Background(), "app.example.com", core.NginxSettings{TLSMode: core.NginxTLSNone})
					want := core.ErrConflict
					if code == "invalid" {
						want = core.ErrValidation
					}
					if !errors.Is(err, want) || !strings.Contains(err.Error(), message) {
						t.Fatalf("got %v", err)
					}
					if errors.Is(err, core.ErrNginxSiteConflict) != (code == "conflict") {
						t.Fatalf("incorrect site collision classification for %s: %v", code, err)
					}
					data, readErr := os.ReadFile(filename)
					if existed {
						if readErr != nil || string(data) != "previous vhost" {
							t.Fatal("previous file not restored")
						}
					} else if !os.IsNotExist(readErr) {
						t.Fatal("new file not removed")
					}
					wantCalls := 1
					if reloaded {
						wantCalls = 2
					}
					if calls != wantCalls {
						t.Fatalf("calls=%d", calls)
					}
				})
			}
		}
	}
}

func TestCertbotFailureKeepsHTTP(t *testing.T) {
	m := testManager(t)
	m.transport = transportFunc(func(ctx context.Context, req request) (response, error) {
		if len(req.IssueCerts) != 1 || req.IssueCerts[0] != "app.example.com" {
			t.Fatal("missing issuance")
		}
		return response{Status: "certbot_failed", Error: "certificate authorization failed", Reloaded: true}, nil
	})
	err := m.EnsureSite(context.Background(), "app.example.com", core.NginxSettings{TLSMode: core.NginxTLSCertbot, CertbotEmail: "ops@example.com"})
	if !errors.Is(err, core.ErrConflict) {
		t.Fatalf("got %v", err)
	}
	data, err := os.ReadFile(filepath.Join(m.cfg.SitesDir, "app.example.com.conf"))
	if err != nil || !strings.Contains(string(data), "proxy_pass http://") || strings.Contains(string(data), "443") {
		t.Fatalf("HTTP not preserved: %v", err)
	}
}

func TestCertbotTwoPhases(t *testing.T) {
	for _, secondFailure := range []bool{false, true} {
		t.Run(fmt.Sprintf("secondFailure=%t", secondFailure), func(t *testing.T) {
			m := testManager(t)
			filename := filepath.Join(m.cfg.SitesDir, "app.example.com.conf")
			calls := 0
			m.transport = transportFunc(func(ctx context.Context, req request) (response, error) {
				calls++
				data, _ := os.ReadFile(filename)
				switch calls {
				case 1:
					if len(req.IssueCerts) != 1 || strings.Contains(string(data), "443") {
						t.Fatal("bad HTTP phase")
					}
					return response{OK: true, Status: "ok", Reloaded: true, Certs: map[string]certificate{"app.example.com": {"/etc/letsencrypt/live/app.example.com/fullchain.pem", "/etc/letsencrypt/live/app.example.com/privkey.pem"}}}, nil
				case 2:
					if len(req.IssueCerts) != 0 || !strings.Contains(string(data), "listen 443 ssl;") {
						t.Fatal("bad TLS phase")
					}
					if secondFailure {
						return response{Status: "nginx_test_failed", Error: "TLS configuration rejected"}, nil
					}
				}
				return response{OK: true, Status: "ok"}, nil
			})
			err := m.EnsureSite(context.Background(), "app.example.com", core.NginxSettings{TLSMode: core.NginxTLSCertbot, CertbotEmail: "ops@example.com"})
			if secondFailure {
				if !errors.Is(err, core.ErrConflict) || calls != 3 {
					t.Fatalf("rollback missing: calls=%d err=%v", calls, err)
				}
				if _, err := os.Stat(filename); !os.IsNotExist(err) {
					t.Fatal("new site not rolled back")
				}
			} else if err != nil || calls != 2 {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
		})
	}
}

func TestSystemdPathTransport(t *testing.T) {
	m := testManager(t)
	writeJSON(t, m.cfg.StatusFile, response{Version: 1, RequestID: "stale", Action: "probe", OK: true, Status: "ok"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		ticker := time.NewTicker(time.Millisecond)
		defer ticker.Stop()
		for {
			data, err := os.ReadFile(m.cfg.TriggerFile)
			var req request
			if err == nil && json.Unmarshal(data, &req) == nil {
				if req.Version != 1 || req.Action != "probe" || req.RequestID == "" {
					done <- fmt.Errorf("invalid trigger")
					return
				}
				status := response{Version: 1, RequestID: req.RequestID, Action: req.Action, OK: true, Status: "ok", NginxVersion: "1.24.0", CertbotFound: true}
				data, _ = json.Marshal(status)
				done <- atomicWrite(m.cfg.StatusFile, data)
				return
			}
			select {
			case <-ctx.Done():
				done <- ctx.Err()
				return
			case <-ticker.C:
			}
		}
	}()
	result, err := m.Probe(ctx, core.NginxSettings{TLSMode: core.NginxTLSNone})
	if helperErr := <-done; helperErr != nil {
		t.Fatal(helperErr)
	}
	if err != nil || result.NginxVersion != "1.24.0" || !result.CertbotFound {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if _, err := os.Stat(m.cfg.TriggerFile + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("trigger temp remains")
	}
}

func TestSystemdTimeoutIgnoresUnrelatedStatus(t *testing.T) {
	for _, stale := range []bool{false, true} {
		t.Run(fmt.Sprint(stale), func(t *testing.T) {
			m := testManager(t)
			m.cfg.ProbeTimeout = 30 * time.Millisecond
			if stale {
				writeJSON(t, m.cfg.StatusFile, response{Version: 1, RequestID: "unrelated", Action: "probe", OK: true, Status: "ok"})
			}
			_, err := m.Probe(context.Background(), core.NginxSettings{TLSMode: core.NginxTLSNone})
			if !errors.Is(err, core.ErrConflict) || !strings.Contains(err.Error(), "bridge helper did not respond within") {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestStatusAndReconcile(t *testing.T) {
	m := testManager(t)
	m.transport = transportFunc(func(context.Context, request) (response, error) { return response{OK: true, Status: "ok"}, nil })
	for _, filename := range []string{"old.example.com.conf", "keep.txt"} {
		if err := os.WriteFile(filepath.Join(m.cfg.SitesDir, filename), []byte("old"), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	failures, err := m.Reconcile(context.Background(), []string{"APP.example.com"}, core.NginxSettings{TLSMode: core.NginxTLSNone})
	if err != nil || len(failures) != 0 {
		t.Fatalf("failures=%v err=%v", failures, err)
	}
	if _, err := os.Stat(filepath.Join(m.cfg.SitesDir, "old.example.com.conf")); !os.IsNotExist(err) {
		t.Fatal("stale vhost remains")
	}
	if _, err := os.Stat(filepath.Join(m.cfg.SitesDir, "keep.txt")); err != nil {
		t.Fatal("unmanaged file removed")
	}
	when := time.Date(2026, 12, 25, 18, 4, 5, 0, time.UTC)
	writeJSON(t, m.cfg.StatusFile, response{Version: 1, RequestID: "last", Action: "apply", Status: "reload_failed", Error: "reload failed", Reloaded: true, FinishedAt: when})
	status := m.Status(context.Background())
	if !status.Supported || !status.BridgeInstalled || !status.LastReloadAt.Equal(when) || status.LastError != "reload failed" || strings.Join(status.ManagedSites, ",") != "app.example.com" {
		t.Fatalf("status=%+v", status)
	}
	if err := m.RemoveSite(context.Background(), "app.example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(m.cfg.SitesDir, "app.example.com.conf")); !os.IsNotExist(err) {
		t.Fatal("site not removed")
	}
}

func TestRequestsSerialized(t *testing.T) {
	m := testManager(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	var mu sync.Mutex
	active, maxActive := 0, 0
	m.transport = transportFunc(func(context.Context, request) (response, error) {
		mu.Lock()
		active++
		if active > maxActive {
			maxActive = active
		}
		first := maxActive == 1 && active == 1
		mu.Unlock()
		if first {
			select {
			case <-entered:
			default:
				close(entered)
			}
			<-release
		}
		mu.Lock()
		active--
		mu.Unlock()
		return response{OK: true, Status: "ok"}, nil
	})
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := m.Probe(context.Background(), core.NginxSettings{TLSMode: core.NginxTLSNone})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	<-entered
	close(release)
	wg.Wait()
	if maxActive != 1 {
		t.Fatal("overlapping bridge requests")
	}
}

func TestStatusReturnsDuringReconcile(t *testing.T) {
	m := testManager(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	m.transport = transportFunc(func(context.Context, request) (response, error) {
		close(entered)
		<-release
		return response{OK: true, Status: "ok"}, nil
	})
	go func() {
		failures, err := m.Reconcile(context.Background(), []string{"app.example.com"}, core.NginxSettings{TLSMode: core.NginxTLSNone})
		if err == nil && len(failures) != 0 {
			err = fmt.Errorf("reconcile failures: %v", failures)
		}
		done <- err
	}()
	defer func() {
		close(release)
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("reconcile never reached the transport")
	}
	statusDone := make(chan core.NginxBridgeStatus, 1)
	go func() { statusDone <- m.Status(context.Background()) }()
	select {
	case status := <-statusDone:
		if !status.Supported || strings.Join(status.ManagedSites, ",") != "app.example.com" {
			t.Fatalf("unexpected status: %+v", status)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("Status blocked behind Reconcile")
	}
}

func TestRealNginxSyntax(t *testing.T) {
	binary, err := exec.LookPath("nginx")
	if err != nil {
		t.Skip("nginx is not in PATH")
	}
	m := testManager(t)
	data, err := m.render("app.example.com", core.NginxSettings{TLSMode: core.NginxTLSNone}, certificate{})
	if err != nil {
		t.Fatal(err)
	}
	// nginx -t binds every listen socket; unprivileged CI runners cannot bind :80
	// and may lack IPv6. Only the listen lines are rewritten in this test copy.
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	freeAddr := probe.Addr().String()
	_ = probe.Close()
	data = []byte(strings.NewReplacer(
		"listen 80;", "listen "+freeAddr+";",
		"listen [::]:80;", "",
	).Replace(string(data)))
	vhost := filepath.Join(m.cfg.SitesDir, "app.example.com.conf")
	if err = atomicWrite(vhost, data); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(t.TempDir(), "nginx.conf")
	text := fmt.Sprintf("pid %s;\nerror_log stderr;\nevents {}\nhttp {\n access_log off;\n map $http_upgrade $connection_upgrade_orbix { default upgrade; '' close; }\n include %s;\n}\n", filepath.ToSlash(filepath.Join(filepath.Dir(filename), "nginx.pid")), filepath.ToSlash(vhost))
	if err = os.WriteFile(filename, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if output, err := exec.CommandContext(ctx, binary, "-t", "-p", filepath.Dir(filename)+string(filepath.Separator), "-c", filename).CombinedOutput(); err != nil {
		t.Fatalf("nginx -t: %v\n%s", err, output)
	}
}

func TestReadStatusRejectsMalformedPayload(t *testing.T) {
	m := testManager(t)
	for _, payload := range []string{`{`, `{}`, `{"version":2,"request_id":"r","action":"probe","status":"ok","ok":true}`, `{"version":1,"request_id":"r","action":"probe","status":"ok","ok":false}`, `{"version":1,"request_id":"r","action":"probe","status":"unknown","ok":false}`} {
		if err := os.WriteFile(m.cfg.StatusFile, []byte(payload), 0o640); err != nil {
			t.Fatal(err)
		}
		if _, err := readStatus(m.cfg.StatusFile); err == nil {
			t.Fatalf("accepted %s", payload)
		}
		if m.Status(context.Background()).BridgeInstalled {
			t.Fatal("malformed status implies installed bridge")
		}
	}
}

func TestUnsupportedAndMissingBridge(t *testing.T) {
	for _, missing := range []bool{false, true} {
		m := testManager(t)
		if missing {
			m.cfg.SitesDir = filepath.Join(t.TempDir(), "missing")
		} else {
			m.cfg.GOOS = "windows"
		}
		_, err := m.Probe(context.Background(), core.NginxSettings{TLSMode: core.NginxTLSNone})
		if !errors.Is(err, core.ErrConflict) {
			t.Fatalf("got %v", err)
		}
	}
}

func TestCertbotUsesReportedCertificate(t *testing.T) {
	m := testManager(t)
	writeJSON(t, m.cfg.StatusFile, response{Version: 1, RequestID: "previous", Action: "apply", Status: "ok", OK: true, Certs: map[string]certificate{"app.example.com": {"/etc/letsencrypt/live/app.example.com/fullchain.pem", "/etc/letsencrypt/live/app.example.com/privkey.pem"}}})
	calls := 0
	m.transport = transportFunc(func(ctx context.Context, req request) (response, error) {
		calls++
		if len(req.IssueCerts) != 0 {
			t.Fatal("existing certificate reissued")
		}
		data, err := os.ReadFile(filepath.Join(m.cfg.SitesDir, "app.example.com.conf"))
		if err != nil || !strings.Contains(string(data), "listen 443 ssl;") {
			t.Fatal("reported certificate not used")
		}
		return response{OK: true, Status: "ok"}, nil
	})
	if err := m.EnsureSite(context.Background(), "app.example.com", core.NginxSettings{TLSMode: core.NginxTLSCertbot, CertbotEmail: "ops@example.com"}); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("calls=%d", calls)
	}
}

func TestRemoveRollbackKeepsCertificates(t *testing.T) {
	m := testManager(t)
	filename := filepath.Join(m.cfg.SitesDir, "app.example.com.conf")
	if err := os.WriteFile(filename, []byte("previous vhost"), 0o640); err != nil {
		t.Fatal(err)
	}
	certificateFile := filepath.Join(t.TempDir(), "certificate.pem")
	if err := os.WriteFile(certificateFile, []byte("certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.transport = transportFunc(func(ctx context.Context, req request) (response, error) {
		if len(req.CheckHostnames) != 0 || len(req.IssueCerts) != 0 {
			t.Fatal("remove must not issue or check certificates")
		}
		return response{Status: "nginx_test_failed", Error: "configuration rejected"}, nil
	})
	if err := m.RemoveSite(context.Background(), "app.example.com"); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("got %v", err)
	}
	data, err := os.ReadFile(filename)
	if err != nil || string(data) != "previous vhost" {
		t.Fatal("remove did not roll back")
	}
	if _, err := os.Stat(certificateFile); err != nil {
		t.Fatal("certificate removed")
	}
}

func TestReconcileReportsHostnameErrors(t *testing.T) {
	m := testManager(t)
	m.transport = transportFunc(func(ctx context.Context, req request) (response, error) {
		if len(req.CheckHostnames) > 0 && req.CheckHostnames[0] == "bad.example.com" {
			return response{Status: "conflict", Error: "already served by legacy"}, nil
		}
		return response{Status: "ok", OK: true}, nil
	})
	failures, err := m.Reconcile(context.Background(), []string{"../invalid", "bad.example.com", "good.example.com"}, core.NginxSettings{TLSMode: core.NginxTLSNone})
	if err != nil || len(failures) != 2 || !errors.Is(failures["../invalid"], core.ErrValidation) || !errors.Is(failures["bad.example.com"], core.ErrConflict) {
		t.Fatalf("failures=%v err=%v", failures, err)
	}
	if _, err := os.Stat(filepath.Join(m.cfg.SitesDir, "good.example.com.conf")); err != nil {
		t.Fatal("good site not reconciled")
	}
}

func TestTimeoutSelection(t *testing.T) {
	for _, tc := range []struct {
		action string
		issue  []string
		want   time.Duration
	}{
		{"probe", nil, 10 * time.Second}, {"apply", nil, 30 * time.Second}, {"apply", []string{"app.example.com"}, 180 * time.Second},
	} {
		m := New(Config{GOOS: "linux"}, nil)
		m.transport = transportFunc(func(ctx context.Context, req request) (response, error) {
			deadline, ok := ctx.Deadline()
			remaining := time.Until(deadline)
			if !ok || remaining > tc.want || remaining < tc.want-time.Second {
				t.Fatalf("timeout=%s want=%s", remaining, tc.want)
			}
			return response{Status: "ok", OK: true}, nil
		})
		if _, err := m.exchange(context.Background(), tc.action, core.NginxSettings{}, nil, tc.issue); err != nil {
			t.Fatal(err)
		}
	}
}
