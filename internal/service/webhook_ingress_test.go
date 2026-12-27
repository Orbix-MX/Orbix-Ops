package service

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/proxy/caddy"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite"
)

func webhookRoutes(s *NetworkService) []caddy.Route {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []caddy.Route
	for _, r := range s.extraRoutes {
		if r.PathPrefix == "/webhooks/*" {
			out = append(out, r)
		}
	}
	return out
}

// TestWebhookIngressRoutesSurviveRestart covers the two regressions this guards against:
// the /webhooks/* route used to live only in memory (lost on orbixd restart), and each new
// hostname replaced the previous one.
func TestWebhookIngressRoutesSurviveRestart(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store := sqlite.NewStore(db)

	// Fresh install: nothing persisted, restore is a no-op.
	fresh := NewNetworkService(NetworkServiceConfig{Repo: store})
	if err := fresh.RestoreWebhookIngressRoutes(ctx, "127.0.0.1:9091"); err != nil {
		t.Fatalf("restore on empty db: %v", err)
	}
	if got := webhookRoutes(fresh); len(got) != 0 {
		t.Fatalf("expected no routes on fresh install, got %+v", got)
	}

	svc := NewNetworkService(NetworkServiceConfig{Repo: store})
	for _, h := range []string{"hooks.example.com", "ci.example.org", "hooks.example.com"} {
		if err := svc.SetWebhookIngressRoute(ctx, h, "127.0.0.1:9091"); err != nil {
			t.Fatalf("set route %s: %v", h, err)
		}
	}
	if got := webhookRoutes(svc); len(got) != 2 {
		t.Fatalf("expected 2 distinct hostnames kept side by side, got %+v", got)
	}

	// Simulated daemon restart: new service over the same SQLite, webhook listener moved.
	restarted := NewNetworkService(NetworkServiceConfig{Repo: store})
	if got := webhookRoutes(restarted); len(got) != 0 {
		t.Fatalf("routes must not exist before restore, got %+v", got)
	}
	if err := restarted.RestoreWebhookIngressRoutes(ctx, "127.0.0.1:19091"); err != nil {
		t.Fatalf("restore: %v", err)
	}
	got := webhookRoutes(restarted)
	if len(got) != 2 || got[0].Hostname != "hooks.example.com" || got[1].Hostname != "ci.example.org" {
		t.Fatalf("unexpected restored routes: %+v", got)
	}
	for _, r := range got {
		if r.Upstream != "127.0.0.1:19091" {
			t.Fatalf("restored route must target the current webhook listener, got %+v", r)
		}
	}
}
