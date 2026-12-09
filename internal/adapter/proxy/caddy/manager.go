package caddy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/process"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/tools"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

const (
	DefaultAdminAddr = "127.0.0.1:2019"
	DefaultProxyAddr = "127.0.0.1:20180"
	caddyAppID       = "_infra_caddy"
)

type Route struct {
	Hostname    string
	Upstream    string // e.g. "127.0.0.1:18000"
	PathPrefix  string // Optional; e.g. "/webhooks/*" for webhook ingress
	DirectHTTPS bool   // When true, serve via Caddy Automatic HTTPS (:443/:80) for GoDaddy/direct DNS
}

type Status struct {
	Running    bool
	AdminAddr  string
	ProxyAddr  string
	RouteCount int
	BinaryPath string
}

type Manager struct {
	adminAddr   string
	proxyAddr   string
	configPath  string
	provisioner *tools.Provisioner
	procMgr     *process.Manager
	httpClient  *http.Client
	logger      *slog.Logger

	mu         sync.Mutex
	started    bool
	binaryPath string
	routes     []Route
}

type ManagerConfig struct {
	AdminAddr   string
	ProxyAddr   string
	DataDir     string
	Provisioner *tools.Provisioner
	ProcManager *process.Manager
	Logger      *slog.Logger
}

func NewManager(cfg ManagerConfig) *Manager {
	adminAddr := cfg.AdminAddr
	if adminAddr == "" {
		adminAddr = DefaultAdminAddr
	}
	proxyAddr := cfg.ProxyAddr
	if proxyAddr == "" {
		proxyAddr = DefaultProxyAddr
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Manager{
		adminAddr:   adminAddr,
		proxyAddr:   proxyAddr,
		configPath:  filepath.Join(cfg.DataDir, "caddy-config.json"),
		provisioner: cfg.Provisioner,
		procMgr:     cfg.ProcManager,
		httpClient:  &http.Client{Timeout: 10 * time.Second},
		logger:      logger,
	}
}

func (m *Manager) ProxyURL() string {
	return "http://" + m.proxyAddr
}

func (m *Manager) ProxyAddr() string {
	return m.proxyAddr
}

// EnsureStarted provisions Caddy if needed, starts it supervised on loopback,
// and waits until Caddy's Admin API responds.
func (m *Manager) EnsureStarted(ctx context.Context) error {
	m.mu.Lock()
	if m.started && m.isAdminReachable(ctx) {
		m.mu.Unlock()
		return nil
	}
	routesCopy := append([]Route(nil), m.routes...)
	m.mu.Unlock()

	binPath, err := m.provisioner.Ensure(ctx, "caddy")
	if err != nil {
		return fmt.Errorf("provision caddy binary: %w", err)
	}

	rawCfg, err := m.buildConfigJSON(routesCopy)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(m.configPath), 0o750); err != nil {
		return fmt.Errorf("create caddy config dir: %w", err)
	}
	if err := os.WriteFile(m.configPath, rawCfg, 0o600); err != nil {
		return fmt.Errorf("write initial caddy config: %w", err)
	}

	// Stop any previous stale handle before starting.
	_ = m.procMgr.StopApp(ctx, caddyAppID, 2*time.Second)

	inst, err := m.procMgr.Start(ctx, process.StartRequest{
		AppID:         caddyAppID,
		DeploymentID:  "caddy-runtime",
		Port:          0,
		RestartPolicy: core.RestartAlways,
		Spec: core.LaunchSpec{
			Command: binPath,
			Args:    []string{"run", "--config", m.configPath},
			WorkDir: filepath.Dir(m.configPath),
			Env: map[string]string{
				"XDG_DATA_HOME":   filepath.Join(filepath.Dir(m.configPath), "caddy-data"),
				"XDG_CONFIG_HOME": filepath.Join(filepath.Dir(m.configPath), "caddy-cfg"),
			},
		},
	})
	if err != nil {
		return fmt.Errorf("start caddy process: %w", err)
	}
	m.procMgr.Promote(caddyAppID, inst.ID)

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if m.isAdminReachable(ctx) {
			m.mu.Lock()
			m.started = true
			m.binaryPath = binPath
			m.mu.Unlock()
			m.logger.Info("caddy reverse proxy started",
				slog.String("admin_addr", m.adminAddr),
				slog.String("proxy_addr", m.proxyAddr),
				slog.Int("pid", inst.PID),
			)
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
	return fmt.Errorf("caddy admin API at %s did not become ready within 10s", m.adminAddr)
}

// ApplyRoutes atomically pushes a new route table to Caddy via its Admin API.
// If Caddy rejects the config, the previous live configuration and snapshot stay intact.
func (m *Manager) ApplyRoutes(ctx context.Context, routes []Route) error {
	if err := m.EnsureStarted(ctx); err != nil {
		return err
	}

	rawCfg, err := m.buildConfigJSON(routes)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+m.adminAddr+"/load", bytes.NewReader(rawCfg))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("post caddy /load: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("caddy rejected configuration (HTTP %d): %s", resp.StatusCode, string(body))
	}

	m.mu.Lock()
	m.routes = append([]Route(nil), routes...)
	m.mu.Unlock()

	if err := os.WriteFile(m.configPath, rawCfg, 0o600); err != nil {
		m.logger.Warn("failed to persist caddy config snapshot", slog.String("error", err.Error()))
	}
	return nil
}

func (m *Manager) Stop(ctx context.Context) error {
	m.mu.Lock()
	m.started = false
	m.mu.Unlock()
	return m.procMgr.StopApp(ctx, caddyAppID, 3*time.Second)
}

func (m *Manager) Status(ctx context.Context) Status {
	m.mu.Lock()
	routeCount := len(m.routes)
	binPath := m.binaryPath
	m.mu.Unlock()

	if binPath == "" {
		if p, ok := m.provisioner.Resolve("caddy"); ok {
			binPath = p
		}
	}

	return Status{
		Running:    m.isAdminReachable(ctx),
		AdminAddr:  m.adminAddr,
		ProxyAddr:  m.proxyAddr,
		RouteCount: routeCount,
		BinaryPath: binPath,
	}
}

func (m *Manager) isAdminReachable(ctx context.Context) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+m.adminAddr+"/config/", nil)
	if err != nil {
		return false
	}
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// buildConfigJSON generates Caddy v2 JSON supporting BOTH:
// 1. orbix_edge (127.0.0.1:20180, Automatic HTTPS disabled) for Cloudflare Tunnel & local routes.
// 2. orbix_direct_https (:443 with Automatic HTTPS / Let's Encrypt) when DirectHTTPS routes exist (GoDaddy/direct DNS).
func (m *Manager) buildConfigJSON(routes []Route) ([]byte, error) {
	sorted := append([]Route(nil), routes...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Hostname != sorted[j].Hostname {
			return sorted[i].Hostname < sorted[j].Hostname
		}
		return len(sorted[i].PathPrefix) > len(sorted[j].PathPrefix)
	})

	buildRouteEntry := func(rt Route) map[string]any {
		matcher := map[string]any{
			"host": []string{rt.Hostname},
		}
		if rt.PathPrefix != "" {
			matcher["path"] = []string{rt.PathPrefix}
		}
		return map[string]any{
			"match": []map[string]any{matcher},
			"handle": []map[string]any{
				{
					"handler":        "reverse_proxy",
					"flush_interval": -1, // Enables unbuffered SSE / LLM token streaming.
					"upstreams": []map[string]any{
						{"dial": rt.Upstream},
					},
				},
			},
			"terminal": true,
		}
	}

	edgeRoutes := make([]map[string]any, 0, len(sorted)+1)
	directRoutes := make([]map[string]any, 0)
	for _, rt := range sorted {
		if rt.Hostname == "" || rt.Upstream == "" {
			continue
		}
		entry := buildRouteEntry(rt)
		if rt.DirectHTTPS {
			directRoutes = append(directRoutes, entry)
		} else {
			edgeRoutes = append(edgeRoutes, entry)
		}
	}

	// Explicit 404 catch-all for unmapped hostnames.
	notFoundRoute := map[string]any{
		"handle": []map[string]any{
			{
				"handler":     "static_response",
				"status_code": 404,
				"body":        "orbix-deploy: no active route for hostname\n",
			},
		},
	}
	edgeRoutes = append(edgeRoutes, notFoundRoute)

	servers := map[string]any{
		"orbix_edge": map[string]any{
			"listen": []string{m.proxyAddr},
			"automatic_https": map[string]any{
				"disable": true,
			},
			"routes": edgeRoutes,
		},
	}

	if len(directRoutes) > 0 {
		directRoutes = append(directRoutes, notFoundRoute)
		servers["orbix_direct_https"] = map[string]any{
			"listen": []string{":443"},
			"routes": directRoutes,
		}
	}

	cfg := map[string]any{
		"admin": map[string]any{
			"listen": m.adminAddr,
		},
		"apps": map[string]any{
			"http": map[string]any{
				"servers": servers,
			},
		},
	}

	return json.MarshalIndent(cfg, "", "  ")
}
