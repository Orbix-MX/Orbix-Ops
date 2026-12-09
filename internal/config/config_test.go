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
