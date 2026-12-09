package logs_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
)

func TestLogManagerRedactionRotationAndStreaming(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// Small max size (300 bytes) to exercise rotation deterministically.
	mgr := logs.NewManager(dir, 300, 2)

	const appID = "app-log-1"
	const secret = "sk-live-secret-token-99999"
	mgr.RegisterSecrets(appID, []string{secret})

	ch, cancel := mgr.Subscribe(appID)
	defer cancel()

	w := mgr.NewStreamWriter(appID, "stdout", "")
	_, _ = w.Write([]byte("booting agent with key=" + secret + "\n"))
	_ = w.Close()

	select {
	case ev := <-ch:
		if strings.Contains(ev.Message, secret) {
			t.Fatalf("live log stream leaked secret: %q", ev.Message)
		}
		if !strings.Contains(ev.Message, "[REDACTED]") {
			t.Fatalf("expected [REDACTED] placeholder, got %q", ev.Message)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for live log entry")
	}

	// Write enough lines to trigger rotation.
	for i := 0; i < 10; i++ {
		mgr.Append(appID, "stdout", "line with secret "+secret+" padding-padding-padding-padding", "")
	}

	if _, err := os.Stat(mgr.AppLogPath(appID) + ".1"); err != nil {
		t.Fatalf("expected rotated backup log file .1: %v", err)
	}

	entries, err := mgr.Tail(appID, 20)
	if err != nil || len(entries) == 0 {
		t.Fatalf("expected tail entries, got len=%d err=%v", len(entries), err)
	}
	for _, e := range entries {
		if strings.Contains(e.Message, secret) {
			t.Fatalf("persisted log leaked secret: %q", e.Message)
		}
	}
}
