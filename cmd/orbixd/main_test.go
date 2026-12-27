package main

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite"
	"github.com/orbix-deploy/orbix-deploy/internal/api"
	"github.com/orbix-deploy/orbix-deploy/internal/config"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
)

// The Admin API reports mcp_enabled from this interface, so "off" must be a nil interface and not an
// interface holding a nil or unused registry.
func TestStartMCPListenerSessionManagerIsNilWhenOff(t *testing.T) {
	t.Parallel()
	db, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "orbix.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store := sqlite.NewStore(db)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	apps := service.NewApplicationService(store, store, logger)
	sessions := service.NewAgentSessionRegistry(nil)
	deps := api.MCPServerDeps{
		Verifier:    service.NewAgentTokenService(service.AgentTokenServiceConfig{Repo: store, Apps: apps, Audit: store, Notifier: sessions, Logger: logger}),
		Sessions:    sessions,
		Apps:        apps,
		Deployments: service.NewDeploymentService(service.DeploymentServiceConfig{Apps: apps, AppRepo: store, Repo: store, Logger: logger}),
		Logs:        logs.NewManager(t.TempDir(), 0, 0),
		Audit:       store,
		Logger:      logger,
	}
	for name, tc := range map[string]struct {
		cfg config.MCPConfig
		on  bool
	}{
		"disabled": {config.MCPConfig{Addr: "127.0.0.1:0"}, false},
		"invalid":  {config.MCPConfig{Enabled: true, Addr: "0.0.0.0:0"}, false},
		"enabled":  {config.MCPConfig{Enabled: true, Addr: "127.0.0.1:0"}, true},
	} {
		listener, manager := startMCPListener(tc.cfg, deps)
		if (listener != nil) != tc.on || (manager != nil) != tc.on {
			t.Errorf("%s: listener=%v manager=%v", name, listener != nil, manager != nil)
		}
		stopMCPListener(listener, logger)
	}
}
