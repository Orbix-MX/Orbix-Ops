package config_test

import (
	"path/filepath"
	"testing"

	"github.com/orbix-deploy/orbix-deploy/internal/config"
)

func TestInitLoadAndIdempotency(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "orbix-data")

	res1, err := config.Init(dir, "127.0.0.1:19090")
	if err != nil {
		t.Fatalf("first init failed: %v", err)
	}
	if !res1.TokenCreated {
		t.Fatal("expected TokenCreated=true on first init")
	}

	tok1, err := config.LoadToken(res1.Config)
	if err != nil || len(tok1) != 64 {
		t.Fatalf("expected 64-char hex token, got len=%d err=%v", len(tok1), err)
	}

	// Second init must preserve existing token.
	res2, err := config.Init(dir, "")
	if err != nil {
		t.Fatalf("second init failed: %v", err)
	}
	if res2.TokenCreated {
		t.Fatal("expected TokenCreated=false on second init")
	}
	if res2.Config.AdminAddr != "127.0.0.1:19090" {
		t.Fatalf("expected preserved admin addr 127.0.0.1:19090, got %s", res2.Config.AdminAddr)
	}

	tok2, err := config.LoadToken(res2.Config)
	if err != nil || tok2 != tok1 {
		t.Fatalf("expected identical token after re-init")
	}
}

func TestPasswordHashAndVerify(t *testing.T) {
	t.Parallel()

	if _, err := config.HashPassword("short"); err == nil {
		t.Fatal("expected error for password shorter than minimum length")
	}

	hash1, err := config.HashPassword("super-secret-password-123")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	hash2, err := config.HashPassword("super-secret-password-123")
	if err != nil {
		t.Fatalf("second HashPassword failed: %v", err)
	}
	if hash1 == hash2 {
		t.Fatal("expected random salt to produce distinct hashes for identical passwords")
	}
	if !config.IsValidPasswordHash(hash1) {
		t.Fatalf("expected valid password hash format: %s", hash1)
	}
	if !config.VerifyPassword(hash1, "super-secret-password-123") {
		t.Fatal("expected VerifyPassword to succeed for matching password")
	}
	if config.VerifyPassword(hash1, "wrong-password-123") {
		t.Fatal("expected VerifyPassword to reject wrong password")
	}
	if config.VerifyPassword("invalid-format", "super-secret-password-123") {
		t.Fatal("expected VerifyPassword to reject malformed hash")
	}
}

func TestWebConfigDefaultsAndEnvOverrides(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "orbix-web-cfg")
	res, err := config.Init(dir, "")
	if err != nil {
		t.Fatalf("init failed: %v", err)
	}
	if res.Config.Web.Enabled {
		t.Fatal("expected Web UI disabled by default")
	}
	if res.Config.Web.Addr != config.DefaultWebAddr {
		t.Fatalf("expected default web addr %s, got %s", config.DefaultWebAddr, res.Config.Web.Addr)
	}
	if res.Config.Web.Username != config.DefaultWebUsername {
		t.Fatalf("expected default web username %s, got %s", config.DefaultWebUsername, res.Config.Web.Username)
	}
	if !res.Config.Web.TrustProxy {
		t.Fatal("expected default trust_proxy=true")
	}

	t.Setenv(config.EnvWebEnabled, "true")
	t.Setenv(config.EnvWebAddr, "0.0.0.0:8080")
	t.Setenv(config.EnvWebUsername, "operator")
	t.Setenv(config.EnvWebAllowedHosts, "Panel.Example.com, localhost, panel.example.com")
	t.Setenv(config.EnvWebPassword, "env-password-12345")

	loaded, err := config.Load(dir)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if !loaded.Web.Enabled || loaded.Web.Addr != "0.0.0.0:8080" || loaded.Web.Username != "operator" {
		t.Fatalf("unexpected loaded web config: %+v", loaded.Web)
	}
	if len(loaded.Web.AllowedHosts) != 2 || loaded.Web.AllowedHosts[0] != "panel.example.com" || loaded.Web.AllowedHosts[1] != "localhost" {
		t.Fatalf("unexpected allowed hosts: %+v", loaded.Web.AllowedHosts)
	}
	resolvedHash, err := config.ResolveWebPasswordHash(loaded)
	if err != nil {
		t.Fatalf("ResolveWebPasswordHash failed: %v", err)
	}
	if !config.VerifyPassword(resolvedHash, "env-password-12345") {
		t.Fatal("expected resolved env password hash to verify")
	}
}
