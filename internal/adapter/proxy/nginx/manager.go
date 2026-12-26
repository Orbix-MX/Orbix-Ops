// Package nginx implements the privileged Nginx bridge protocol.
package nginx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

type Config struct {
	SitesDir, AcmeWebroot, UpstreamAddr, ReloadMode, TriggerFile, StatusFile string
	AllowedCertDirs                                                          []string
	HelperPath                                                               string
	GOOS                                                                     string
	Now                                                                      func() time.Time
	RequestID                                                                func() string
	ProbeTimeout, ApplyTimeout, CertTimeout                                  time.Duration
	transport                                                                transport
}

type Manager struct {
	cfg       Config
	logger    *slog.Logger
	mu        sync.Mutex
	transport transport
}

func New(cfg Config, logger *slog.Logger) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.GOOS == "" {
		cfg.GOOS = runtime.GOOS
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.RequestID == nil {
		cfg.RequestID = func() string {
			var id [16]byte
			if _, err := rand.Read(id[:]); err != nil {
				panic("request ID entropy unavailable")
			}
			return hex.EncodeToString(id[:])
		}
	}
	if cfg.HelperPath == "" {
		cfg.HelperPath = "/usr/local/libexec/orbix-nginx-reload"
	}
	if cfg.ReloadMode == "" {
		cfg.ReloadMode = "systemd_path"
	}
	if cfg.ProbeTimeout <= 0 {
		cfg.ProbeTimeout = 10 * time.Second
	}
	if cfg.ApplyTimeout <= 0 {
		cfg.ApplyTimeout = 30 * time.Second
	}
	if cfg.CertTimeout <= 0 {
		cfg.CertTimeout = 180 * time.Second
	}
	cfg.AllowedCertDirs = append([]string(nil), cfg.AllowedCertDirs...)
	m := &Manager{cfg: cfg, logger: logger, transport: cfg.transport}
	if m.transport == nil {
		m.transport = fileTransport{cfg}
	}
	return m
}

func (m *Manager) ready(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("%w: %v", core.ErrConflict, err)
	}
	if m.cfg.GOOS != "linux" {
		return fmt.Errorf("%w: nginx bridge is only supported on Linux", core.ErrConflict)
	}
	info, err := os.Stat(m.cfg.SitesDir)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("%w: bridge not installed: run sudo bash setup-nginx-bridge.sh (Linux release tarball; installers/linux/ in the repo)", core.ErrConflict)
	}
	return nil
}

func (m *Manager) exchange(ctx context.Context, action string, s core.NginxSettings, hosts, issue []string) (response, error) {
	timeout := m.cfg.ApplyTimeout
	if action == "probe" {
		timeout = m.cfg.ProbeTimeout
	} else if len(issue) > 0 {
		timeout = m.cfg.CertTimeout
	}
	if hosts == nil {
		hosts = []string{}
	}
	req := request{Version: 1, RequestID: m.cfg.RequestID(), Action: action, TLSMode: string(s.TLSMode), CertbotEmail: s.CertbotEmail, CheckHostnames: hosts, IssueCerts: issue, WildcardCertPath: s.WildcardCertPath, WildcardKeyPath: s.WildcardKeyPath}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	started := m.cfg.Now()
	status, err := m.transport.Exchange(callCtx, req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(callCtx.Err(), context.DeadlineExceeded) {
			return status, fmt.Errorf("%w: bridge helper did not respond within %gs", core.ErrConflict, timeout.Seconds())
		}
		return status, fmt.Errorf("%w: bridge helper: %v", core.ErrConflict, err)
	}
	m.logger.DebugContext(ctx, "nginx bridge answered", "action", action, "status", status.Status, "duration", m.cfg.Now().Sub(started))
	if !status.OK {
		kind := core.ErrConflict
		if status.Status == "invalid" {
			kind = core.ErrValidation
		} else if status.Status == "conflict" {
			kind = core.ErrNginxSiteConflict
		}
		message := status.Error
		if message == "" {
			message = "bridge helper returned " + status.Status
		}
		return status, fmt.Errorf("%w: %s", kind, message)
	}
	return status, nil
}

func (m *Manager) Probe(ctx context.Context, s core.NginxSettings) (core.NginxProbeResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.validateSettings(s)
	if err != nil {
		return core.NginxProbeResult{}, err
	}
	if err = m.ready(ctx); err != nil {
		return core.NginxProbeResult{}, err
	}
	status, err := m.exchange(ctx, "probe", s, nil, nil)
	return core.NginxProbeResult{NginxVersion: status.NginxVersion, CertbotFound: status.CertbotFound, WildcardReadable: status.WildcardReadable}, err
}

func (m *Manager) EnsureSite(ctx context.Context, hostname string, s core.NginxSettings) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ensureSite(ctx, hostname, s)
}

func (m *Manager) ensureSite(ctx context.Context, hostname string, s core.NginxSettings) error {
	h, err := normalizeHostname(hostname)
	if err != nil {
		return err
	}
	s, err = m.validateSettings(s)
	if err != nil {
		return err
	}
	if err = m.ready(ctx); err != nil {
		return err
	}
	filename := filepath.Join(m.cfg.SitesDir, h+".conf")
	previous, readErr := os.ReadFile(filename)
	if readErr != nil && !os.IsNotExist(readErr) {
		return fmt.Errorf("%w: read previous vhost: %v", core.ErrConflict, readErr)
	}
	var cert certificate
	if status, err := readStatus(m.cfg.StatusFile); err == nil {
		cert = status.Certs[h]
	}
	issue := []string(nil)
	if s.TLSMode == core.NginxTLSCertbot && (cert.CertPath == "" || cert.KeyPath == "") {
		issue = []string{h}
	}
	// A successful issuance is followed by a second apply that enables HTTPS.
	for phase := 0; phase < 2; phase++ {
		data, err := m.render(h, s, cert)
		if err != nil {
			if phase > 0 {
				return m.rollback(ctx, filename, previous, readErr == nil, true, err)
			}
			return err
		}
		if err = atomicWrite(filename, data); err != nil {
			failure := fmt.Errorf("%w: write vhost: %v", core.ErrConflict, err)
			if phase > 0 {
				return m.rollback(ctx, filename, previous, readErr == nil, true, failure)
			}
			return failure
		}
		status, err := m.exchange(ctx, "apply", s, []string{h}, issue)
		if err != nil {
			if status.Status == "certbot_failed" {
				return err
			}
			return m.rollback(ctx, filename, previous, readErr == nil, status.Reloaded || phase > 0, err)
		}
		if len(issue) == 0 {
			return nil
		}
		cert = status.Certs[h]
		if cert.CertPath == "" || cert.KeyPath == "" {
			return fmt.Errorf("%w: certificate issuance did not return a certificate for %s; HTTP remains active", core.ErrConflict, h)
		}
		issue = nil
	}
	return nil
}

func (m *Manager) rollback(ctx context.Context, filename string, previous []byte, existed, reloaded bool, cause error) error {
	var err error
	if existed {
		err = atomicWrite(filename, previous)
	} else {
		err = os.Remove(filename)
		if os.IsNotExist(err) {
			err = nil
		}
	}
	if err != nil {
		return fmt.Errorf("%w; rollback failed: %v", cause, err)
	}
	if reloaded {
		// A canceled caller must not prevent restoring the previously active configuration.
		_, err = m.exchange(context.WithoutCancel(ctx), "apply", core.NginxSettings{}, nil, nil)
		if err != nil {
			return fmt.Errorf("%w; rollback apply failed: %v", cause, err)
		}
	}
	return cause
}

func (m *Manager) RemoveSite(ctx context.Context, hostname string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.removeSite(ctx, hostname)
}

func (m *Manager) removeSite(ctx context.Context, hostname string) error {
	h, err := normalizeHostname(hostname)
	if err != nil {
		return err
	}
	if err = m.ready(ctx); err != nil {
		return err
	}
	filename := filepath.Join(m.cfg.SitesDir, h+".conf")
	previous, err := os.ReadFile(filename)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: read vhost: %v", core.ErrConflict, err)
	}
	if err = os.Remove(filename); err != nil {
		return fmt.Errorf("%w: remove vhost: %v", core.ErrConflict, err)
	}
	status, err := m.exchange(ctx, "apply", core.NginxSettings{}, nil, nil)
	if err != nil {
		return m.rollback(ctx, filename, previous, true, status.Reloaded, err)
	}
	return nil
}

func (m *Manager) Reconcile(ctx context.Context, hostnames []string, s core.NginxSettings) (map[string]error, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	failures := make(map[string]error)
	keep := make(map[string]bool)
	// Validate the complete desired set before pruning, so an invalid entry cannot delete a site.
	for _, raw := range hostnames {
		h, err := normalizeHostname(raw)
		if err != nil {
			failures[raw] = err
		} else {
			keep[h] = true
		}
	}
	if _, err := m.validateSettings(s); err != nil {
		return failures, err
	}
	if err := m.ready(ctx); err != nil {
		return failures, err
	}
	for _, raw := range hostnames {
		if failures[raw] == nil {
			if err := m.ensureSite(ctx, raw, s); err != nil {
				failures[raw] = err
			}
		}
	}
	entries, err := os.ReadDir(m.cfg.SitesDir)
	if err != nil {
		return failures, fmt.Errorf("%w: list managed sites: %v", core.ErrConflict, err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".conf") {
			continue
		}
		h := strings.TrimSuffix(entry.Name(), ".conf")
		if !keep[h] {
			if err := m.removeSite(ctx, h); err != nil {
				failures[h] = err
			}
		}
	}
	return failures, nil
}

func (m *Manager) Status(ctx context.Context) core.NginxBridgeStatus {
	// Config is immutable after construction. Read the atomically published files
	// without the operation mutex, which may be held throughout certificate issuance.
	result := core.NginxBridgeStatus{Supported: m.cfg.GOOS == "linux", ReloadMode: m.cfg.ReloadMode, SitesDir: m.cfg.SitesDir, ManagedSites: []string{}}
	if ctx.Err() != nil {
		result.LastError = ctx.Err().Error()
		return result
	}
	entries, err := os.ReadDir(m.cfg.SitesDir)
	if err != nil {
		result.LastError = "bridge sites directory is unavailable"
		return result
	}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".conf") {
			result.ManagedSites = append(result.ManagedSites, strings.TrimSuffix(entry.Name(), ".conf"))
		}
	}
	if status, err := readStatus(m.cfg.StatusFile); err == nil {
		result.BridgeInstalled = true
		result.LastError = status.Error
		if status.Reloaded {
			result.LastReloadAt = status.FinishedAt
		}
	}
	return result
}
