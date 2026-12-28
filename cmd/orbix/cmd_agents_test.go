package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite"
	"github.com/orbix-deploy/orbix-deploy/internal/api"
	"github.com/orbix-deploy/orbix-deploy/internal/config"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

func TestAgentExpiryValidation(t *testing.T) {
	for _, value := range []string{"0d", "366d", "90", "-1d", "1h", "", "1.5d"} {
		if _, err := parseAgentExpiry(value); err == nil {
			t.Fatalf("accepted %q", value)
		}
	}
	for _, value := range []string{"1d", "90d", "365d"} {
		if _, err := parseAgentExpiry(value); err != nil {
			t.Fatal(err)
		}
	}
}
func TestAgentCLIRealAdmin(t *testing.T) {
	ctx := context.Background()
	data := t.TempDir()
	init, err := config.Init(data, "")
	if err != nil {
		t.Fatal(err)
	}
	token, err := config.LoadToken(init.Config)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sqlite.Open(ctx, filepath.Join(data, "cli.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := sqlite.NewStore(db)
	apps := service.NewApplicationService(store, store, nil)
	if _, err := apps.Create(ctx, "test", core.Application{Name: "demo", IsDraft: true}); err != nil {
		t.Fatal(err)
	}
	tokens := service.NewAgentTokenService(service.AgentTokenServiceConfig{Repo: store, Apps: apps, Audit: store})
	server := httptest.NewServer(api.NewAdminServer(api.AdminServerDeps{AdminToken: token, Apps: apps, AgentTokens: tokens}).Handler())
	defer server.Close()
	run := func(args ...string) error {
		root := newRootCmd(&cliOptions{})
		root.SetArgs(append([]string{"--data-dir", data, "--admin-addr", strings.TrimPrefix(server.URL, "http://"), "--json"}, args...))
		return root.Execute()
	}
	for _, args := range [][]string{{"apps", "agent-logs", "enable", "demo"}, {"apps", "agent-logs", "status", "demo"}, {"apps", "agent-logs", "status"}, {"apps", "agent-logs", "disable", "demo"}, {"agents", "tokens", "list"}, {"agents", "sessions", "list"}} {
		if err := run(args...); err != nil {
			t.Fatal(args, err)
		}
	}
	// Capture the one-time secret without emitting it in test output.
	output, err := os.CreateTemp(t.TempDir(), "create-output-*.json")
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdout
	os.Stdout = output
	createErr := run("agents", "tokens", "create", "--name", "cli-reader", "--apps", "demo", "--expires", "90d")
	os.Stdout = previous
	if err := output.Close(); err != nil {
		t.Fatal(err)
	}
	if createErr != nil {
		t.Fatal(createErr)
	}
	body, err := os.ReadFile(output.Name())
	if err != nil {
		t.Fatal(err)
	}
	var out contracts.CreateAgentTokenResponse
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.VerifyAgentToken(ctx, out.Plaintext); err != nil {
		t.Fatal("CLI-created token did not verify", err)
	}

	if err := run("agents", "tokens", "revoke", out.Token.ID); err != nil {
		t.Fatal(err)
	}
	if err := run("agents", "tokens", "create", "--name", "bad", "--apps", "demo", "--expires", "0d"); err == nil {
		t.Fatal("accepted invalid expiry")
	}
}
func TestMCPConfigureValidatesBeforeSaving(t *testing.T) {
	data := t.TempDir()
	run := func(args ...string) error {
		root := newRootCmd(&cliOptions{})
		root.SetArgs(append([]string{"--data-dir", data, "--json", "mcp"}, args...))
		return root.Execute()
	}
	if err := run("configure", "--enable", "--addr", "0.0.0.0:9093"); err == nil {
		t.Fatal("public bind without hosts accepted")
	}
	cfg, err := config.Load(data)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MCP.Enabled {
		t.Fatal("invalid configuration persisted")
	}
	if err := run("configure", "--enable", "--addr", "0.0.0.0:9093", "--allowed-hosts", "mcp.example.com"); err != nil {
		t.Fatal(err)
	}
	cfg, err = config.Load(data)
	if err != nil || !cfg.MCP.Enabled || cfg.MCP.AllowedHosts[0] != "mcp.example.com" {
		t.Fatal("configuration not saved", err)
	}
	if err := run("status"); err != nil {
		t.Fatal(err)
	}
	if err := run("configure", "--enable", "--disable"); err == nil {
		t.Fatal("conflicting flags accepted")
	}
	if err := run("configure", "--disable"); err != nil {
		t.Fatal(err)
	}
}
