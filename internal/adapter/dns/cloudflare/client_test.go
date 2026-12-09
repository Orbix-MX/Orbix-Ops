package cloudflare_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/dns/cloudflare"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

func TestCloudflareClientDNSConflictProtectionAndTunnelIngress(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	var lastIngress []cloudflare.IngressRule
	records := map[string][]cloudflare.DNSRecord{
		"taken.example.com": {
			{ID: "ext-1", Type: "A", Name: "taken.example.com", Content: "203.0.113.10", Comment: "manual"},
		},
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cf-scoped-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":10000,"message":"Authentication error"}]}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user/tokens/verify":
			_, _ = w.Write([]byte(`{"success":true,"result":{"status":"active"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			if r.URL.Query().Get("name") == "example.com" {
				_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"zone-123","name":"example.com"}]}`))
			} else {
				_, _ = w.Write([]byte(`{"success":true,"result":[]}`))
			}
		case r.Method == http.MethodGet && r.URL.Path == "/zones/zone-123/dns_records":
			name := r.URL.Query().Get("name")
			list := records[name]
			if list == nil {
				list = []cloudflare.DNSRecord{}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": list})
		case r.Method == http.MethodPost && r.URL.Path == "/zones/zone-123/dns_records":
			var req cloudflare.DNSRecord
			_ = json.NewDecoder(r.Body).Decode(&req)
			req.ID = "rec-orbix-1"
			records[req.Name] = []cloudflare.DNSRecord{req}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": req})
		case r.Method == http.MethodPost && r.URL.Path == "/accounts/acc-1/cfd_tunnel":
			_, _ = w.Write([]byte(`{"success":true,"result":{"id":"tun-999","name":"orbix-main","status":"inactive","token":"eyJ-tun-token"}}`))
		case r.Method == http.MethodPut && r.URL.Path == "/accounts/acc-1/cfd_tunnel/tun-999/configurations":
			var body struct {
				Config struct {
					Ingress []cloudflare.IngressRule `json:"ingress"`
				} `json:"config"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			lastIngress = body.Config.Ingress
			_, _ = w.Write([]byte(`{"success":true,"result":{}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":404,"message":"not found"}]}`))
		}
	}))
	defer ts.Close()

	cf := cloudflare.NewClientWithBaseURL(ts.URL, "cf-scoped-token")

	if err := cf.VerifyToken(ctx); err != nil {
		t.Fatalf("verify token: %v", err)
	}

	// Zone lookup walks agent.example.com -> example.com.
	z, err := cf.FindZoneForHostname(ctx, "agent.example.com")
	if err != nil || z.ID != "zone-123" {
		t.Fatalf("find zone failed: %+v err=%v", z, err)
	}

	// Must refuse to overwrite existing unmanaged DNS record.
	if _, err := cf.EnsureManagedCNAME(ctx, z.ID, "taken.example.com", "tun-999.cfargotunnel.com"); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("expected ErrConflict for unmanaged DNS record, got %v", err)
	}

	// Must create managed proxied CNAME for free hostname.
	rec, err := cf.EnsureManagedCNAME(ctx, z.ID, "agent.example.com", "tun-999.cfargotunnel.com")
	if err != nil || rec.ID != "rec-orbix-1" || !rec.Proxied {
		t.Fatalf("create managed CNAME failed: %+v err=%v", rec, err)
	}

	// Tunnel creation & ingress update.
	tun, err := cf.CreateTunnel(ctx, "acc-1", "orbix-main")
	if err != nil || tun.ID != "tun-999" || tun.Token == "" {
		t.Fatalf("create tunnel failed: %+v err=%v", tun, err)
	}

	if err := cf.UpdateTunnelIngress(ctx, "acc-1", tun.ID, []string{"agent.example.com"}, "http://127.0.0.1:20180"); err != nil {
		t.Fatalf("update tunnel ingress: %v", err)
	}
	if len(lastIngress) != 2 || lastIngress[0].Hostname != "agent.example.com" || lastIngress[1].Service != "http_status:404" {
		t.Fatalf("unexpected tunnel ingress rules: %+v", lastIngress)
	}
}
