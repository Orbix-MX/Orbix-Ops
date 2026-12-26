package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/orbix-deploy/orbix-deploy/internal/config"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

func TestProxyCLIStatusAndConfigure(t *testing.T) {
	for _, tc := range []struct {
		name      string
		args      []string
		wantSetup bool
		enabled   bool
		tls       string
	}{
		{"status", []string{"proxy", "status"}, false, false, ""},
		{"enable_certbot", []string{"proxy", "nginx", "configure", "--enable", "--tls", "certbot", "--certbot-email", "ops@example.com"}, true, true, "certbot"},
		{"disable", []string{"proxy", "nginx", "configure", "--disable"}, true, false, "none"},
		{"preserve_enabled", []string{"proxy", "nginx", "configure", "--tls", "none"}, true, true, "none"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var request contracts.NginxSetupRequest
			var setupCalled bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") == "" {
					t.Error("missing bearer token")
				}
				switch r.URL.Path {
				case "/api/v1/proxy/status":
					if r.Method != http.MethodGet {
						t.Errorf("method=%s", r.Method)
					}
					_ = json.NewEncoder(w).Encode(contracts.ProxyStatusDTO{Nginx: contracts.NginxStatusDTO{Enabled: true, TLSMode: "none", ManagedSites: []string{}}})
				case "/api/v1/proxy/nginx/setup":
					if r.Method != http.MethodPost {
						t.Errorf("method=%s", r.Method)
					}
					setupCalled = true
					if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
						t.Error(err)
					}
					_ = json.NewEncoder(w).Encode(contracts.NginxStatusDTO{Enabled: request.Enabled, TLSMode: request.TLSMode})
				default:
					t.Errorf("unexpected path=%s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			dir := t.TempDir()
			if _, err := config.Init(dir, server.URL); err != nil {
				t.Fatal(err)
			}
			root := newRootCmd(&cliOptions{})
			root.SetArgs(append([]string{"--data-dir", dir, "--json"}, tc.args...))
			if err := root.Execute(); err != nil {
				t.Fatal(err)
			}
			if setupCalled != tc.wantSetup {
				t.Fatalf("setup called=%v", setupCalled)
			}
			if setupCalled && (request.Enabled != tc.enabled || request.TLSMode != tc.tls) {
				t.Fatalf("request=%+v", request)
			}
			if tc.name == "enable_certbot" && request.CertbotEmail != "ops@example.com" {
				t.Fatalf("email=%s", request.CertbotEmail)
			}
		})
	}
}

func TestProxyCLIRejectsEnableAndDisable(t *testing.T) {
	root := newRootCmd(&cliOptions{})
	root.SetArgs([]string{"proxy", "nginx", "configure", "--enable", "--disable"})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "mutually exclusive") {
		t.Fatalf("expected flag conflict, got %v", err)
	}
}
