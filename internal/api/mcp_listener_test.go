package api_test

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/api"
	"github.com/orbix-deploy/orbix-deploy/internal/config"
)

func (e *mcpEnv) deps() api.MCPServerDeps {
	return api.MCPServerDeps{Verifier: e.mcpBackend, Sessions: e.sessions, Apps: e.mcpBackend, Deployments: e.mcpBackend, Logs: e.logs, Audit: e.mcpBackend}
}

func TestMCPListenerFailsClosed(t *testing.T) {
	t.Parallel()
	env := newMCPEnv(t, nil)
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	noVerifier := env.deps()
	noVerifier.Verifier = nil

	if l, err := api.StartMCPListener(config.MCPConfig{Addr: "127.0.0.1:0"}, env.deps()); l != nil || err != nil {
		t.Errorf("disabled: %v, %v", l, err)
	}
	for name, tc := range map[string]struct {
		cfg  config.MCPConfig
		deps api.MCPServerDeps
	}{
		"public bind without allowed_hosts": {config.MCPConfig{Enabled: true, Addr: "0.0.0.0:0"}, env.deps()},
		"bad address":                       {config.MCPConfig{Enabled: true, Addr: "nonsense"}, env.deps()},
		"no verifier":                       {config.MCPConfig{Enabled: true, Addr: "127.0.0.1:0"}, noVerifier},
		"port in use":                       {config.MCPConfig{Enabled: true, Addr: busy.Addr().String()}, env.deps()},
	} {
		if l, err := api.StartMCPListener(tc.cfg, tc.deps); err == nil || l != nil {
			_ = l.Shutdown(context.Background())
			t.Errorf("%s: the listener must not start", name)
		}
	}
	if err := (*api.MCPListener)(nil).Shutdown(context.Background()); err != nil {
		t.Errorf("nil listener: %v", err)
	}
}

// Shutdown must not wait for a 30 s follow, and must write the grouped audit events.
func TestMCPListenerShutdownEndsOpenFollows(t *testing.T) {
	t.Parallel()
	bothProtocols(t, func(t *testing.T, version string) {
		env := newMCPEnv(t, nil)
		l, err := api.StartMCPListener(config.MCPConfig{Enabled: true, Addr: "127.0.0.1:0"}, env.deps())
		if err != nil {
			t.Fatal(err)
		}
		env.url = "http://" + l.Addr().String() + "/mcp"
		cs := env.connect("tok-api1", version)
		env.call(cs, "follow_logs", args{"app": "api", "wait_seconds": 0})
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = callTool(cs, "follow_logs", args{"app": "api", "wait_seconds": 30})
		}()
		eventually(t, "the follow to open", func() bool {
			s := env.sessions.ListAgentSessions()
			return len(s) == 1 && s[0].OpenFollows == 1
		})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		start := time.Now()
		if err := l.Shutdown(ctx); err != nil {
			t.Fatalf("shutdown: %v", err)
		}
		<-done
		if elapsed := time.Since(start); elapsed > 3*time.Second {
			t.Errorf("shutdown took %s", elapsed)
		}
		if n := len(env.auditEvents()); n != 1 {
			t.Errorf("%d audit events after shutdown, want the grouped follow", n)
		}
		if _, err := http.Get(env.url); err == nil {
			t.Error("the port is still open")
		}
		if err := l.Shutdown(ctx); err != nil {
			t.Errorf("second shutdown: %v", err)
		}
	})
}
