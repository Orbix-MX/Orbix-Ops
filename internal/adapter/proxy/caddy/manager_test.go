package caddy_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/process"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/proxy/caddy"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/tools"
)

func freeLoopbackAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("find free port: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func TestCaddyRealProxyAtomicSwitchAndUnmapped404(t *testing.T) {
	if os.Getenv("ORBIX_SKIP_NETWORK_TESTS") == "1" {
		t.Skip("skipping network test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	// Share a cache dir under TEMP so repeated test runs don't re-download Caddy.
	binCache := filepath.Join(os.TempDir(), "orbix-test-bin-cache")
	prov := tools.NewProvisioner(binCache)

	workDir := t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	logMgr := logs.NewManager(filepath.Join(workDir, "logs"), 0, 0)
	procMgr := process.NewManager(logMgr, logger)
	defer procMgr.ShutdownAll(context.Background())

	adminAddr := freeLoopbackAddr(t)
	proxyAddr := freeLoopbackAddr(t)

	mgr := caddy.NewManager(caddy.ManagerConfig{
		AdminAddr:   adminAddr,
		ProxyAddr:   proxyAddr,
		DataDir:     workDir,
		Provisioner: prov,
		ProcManager: procMgr,
		Logger:      logger,
	})
	defer mgr.Stop(context.Background())

	// Spin up two real backend servers simulating v1 and v2 releases.
	v1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, "release-v1")
	}))
	defer v1.Close()

	v2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, "release-v2")
	}))
	defer v2.Close()

	v1Addr := strings.TrimPrefix(v1.URL, "http://")
	v2Addr := strings.TrimPrefix(v2.URL, "http://")

	// 1. Apply route pointing agent.orbix.local -> v1.
	if err := mgr.ApplyRoutes(ctx, []caddy.Route{
		{Hostname: "agent.orbix.local", Upstream: v1Addr},
	}); err != nil {
		t.Fatalf("apply v1 route: %v", err)
	}

	callProxy := func(host string) (int, string) {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+proxyAddr+"/health", nil)
		req.Host = host
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("call proxy for %s: %v", host, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}

	if code, body := callProxy("agent.orbix.local"); code != 200 || body != "release-v1" {
		t.Fatalf("expected 200 release-v1, got %d %q", code, body)
	}

	// 2. Unmapped hostname MUST return 404.
	if code, _ := callProxy("unknown.orbix.local"); code != 404 {
		t.Fatalf("expected 404 for unmapped host, got %d", code)
	}

	// 3. Atomic upstream swap to v2 (simulates blue-green promote).
	if err := mgr.ApplyRoutes(ctx, []caddy.Route{
		{Hostname: "agent.orbix.local", Upstream: v2Addr},
	}); err != nil {
		t.Fatalf("apply v2 route: %v", err)
	}
	if code, body := callProxy("agent.orbix.local"); code != 200 || body != "release-v2" {
		t.Fatalf("expected 200 release-v2 after atomic swap, got %d %q", code, body)
	}

	st := mgr.Status(ctx)
	if !st.Running || st.RouteCount != 1 {
		t.Fatalf("unexpected caddy status: %+v", st)
	}
}
