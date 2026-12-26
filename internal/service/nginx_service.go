package service

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

const (
	settingNginxEnabled = "nginx_enabled"
	settingNginxTLSMode = "nginx_tls_mode"
	settingNginxEmail   = "nginx_certbot_email"
	settingNginxCert    = "nginx_wildcard_cert_path"
	settingNginxKey     = "nginx_wildcard_key_path"
)

var nginxCertbotEmailPattern = regexp.MustCompile(`^[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,63}$`)

type NginxSetupRequest struct {
	Enabled          bool
	TLSMode          string
	CertbotEmail     string
	WildcardCertPath string
	WildcardKeyPath  string
}

type NginxStatusView struct {
	core.NginxBridgeStatus
	Enabled       bool
	TLSMode       core.NginxTLSMode
	CertbotEmail  string
	CertbotFound  bool
	NginxVersion  string
	BootstrapHint string
}

type ProxyStatusView struct {
	CaddyRunning    bool
	CaddyProxyAddr  string
	CaddyRouteCount int
	Nginx           NginxStatusView
}

func (s *NetworkService) loadNginxSettings(ctx context.Context) core.NginxSettings {
	get := func(key string) string { value, _ := s.repo.GetSystemSetting(ctx, key); return value }
	mode := core.NginxTLSMode(get(settingNginxTLSMode))
	if !mode.Valid() {
		mode = core.NginxTLSNone
	}
	return core.NginxSettings{Enabled: get(settingNginxEnabled) == "true", TLSMode: mode,
		CertbotEmail: get(settingNginxEmail), WildcardCertPath: get(settingNginxCert), WildcardKeyPath: get(settingNginxKey)}
}

// validateNginxCertPath rejects traversal before cleaning. The privileged probe
// additionally resolves symlinks and checks readability using its root-owned policy.
func (s *NetworkService) validateNginxCertPath(field, value string) (string, error) {
	invalid := func() (string, error) {
		return "", core.NewValidationError(field, "must be an absolute path within nginx allowed_cert_dirs without '..'")
	}
	for _, part := range strings.FieldsFunc(value, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == ".." {
			return invalid()
		}
	}
	if strings.ContainsAny(value, "\x00\r\n") || !filepath.IsAbs(value) {
		return invalid()
	}
	clean := filepath.Clean(value)
	for _, root := range s.nginxAllowedCertDirs {
		if !filepath.IsAbs(root) {
			continue
		}
		rel, err := filepath.Rel(filepath.Clean(root), clean)
		if err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
			return clean, nil
		}
	}
	return invalid()
}

func (s *NetworkService) SetupNginx(ctx context.Context, actor string, req NginxSetupRequest) (NginxStatusView, error) {
	s.nginxMu.Lock()
	defer s.nginxMu.Unlock()
	previous := s.loadNginxSettings(ctx)
	settings := core.NginxSettings{Enabled: req.Enabled, TLSMode: core.NginxTLSMode(req.TLSMode), CertbotEmail: strings.TrimSpace(req.CertbotEmail)}
	if !req.Enabled {
		settings = previous
		settings.Enabled = false
	}
	if req.Enabled && !settings.TLSMode.Valid() {
		return NginxStatusView{}, core.NewValidationError("tls_mode", "must be one of: none, certbot, wildcard")
	}
	if req.Enabled && settings.TLSMode == core.NginxTLSCertbot {
		if !nginxCertbotEmailPattern.MatchString(settings.CertbotEmail) {
			return NginxStatusView{}, core.NewValidationError("certbot_email", "a valid email address is required for certbot")
		}
	}
	if req.Enabled && settings.TLSMode == core.NginxTLSWildcard {
		var err error
		settings.WildcardCertPath, err = s.validateNginxCertPath("wildcard_cert_path", req.WildcardCertPath)
		if err != nil {
			return NginxStatusView{}, err
		}
		settings.WildcardKeyPath, err = s.validateNginxCertPath("wildcard_key_path", req.WildcardKeyPath)
		if err != nil {
			return NginxStatusView{}, err
		}
	}
	if s.goos != "linux" {
		return NginxStatusView{}, fmt.Errorf("%w: nginx bridge is only supported on Linux", core.ErrConflict)
	}
	domains, err := s.nginxDomains(ctx)
	if err != nil {
		return NginxStatusView{}, err
	}
	if !settings.Enabled && len(domains) > 0 {
		return NginxStatusView{}, fmt.Errorf("%w: cannot disable nginx while domains use nginx_https: %s; remove them or change their exposure mode first", core.ErrConflict, strings.Join(nginxHostnames(domains), ", "))
	}
	if settings.Enabled {
		if s.nginxMgr == nil {
			return NginxStatusView{}, fmt.Errorf("%w: nginx bridge unavailable; run 'sudo bash setup-nginx-bridge.sh' (Linux release tarball; installers/linux/ in the repo)", core.ErrConflict)
		}
		probe, err := s.nginxMgr.Probe(ctx, settings)
		if err != nil {
			return NginxStatusView{}, fmt.Errorf("%w: nginx bridge probe failed: %v", core.ErrConflict, err)
		}
		if settings.TLSMode == core.NginxTLSCertbot && !probe.CertbotFound {
			return NginxStatusView{}, fmt.Errorf("%w: certbot not installed; install certbot before enabling this TLS mode", core.ErrConflict)
		}
		if settings.TLSMode == core.NginxTLSWildcard && !probe.WildcardReadable {
			return NginxStatusView{}, fmt.Errorf("%w: wildcard certificate or key is not readable by the nginx bridge helper", core.ErrConflict)
		}
		s.nginxProbeMu.Lock()
		s.nginxProbe = probe
		s.nginxProbeMu.Unlock()
	}
	if err := s.persistNginxSettings(ctx, settings); err != nil {
		rollbackErr := s.persistNginxSettings(context.WithoutCancel(ctx), previous)
		return NginxStatusView{}, errors.Join(err, rollbackErr)
	}
	if settings.Enabled && settings != previous && len(domains) > 0 {
		go func() {
			reconcileCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Duration(len(domains)+1)*3*time.Minute)
			defer cancel()
			// Load current settings and domains under the mutation lock so queued
			// changes or removals cannot resurrect a stale vhost.
			if err := s.ReconcileNginx(reconcileCtx); err != nil {
				s.logger.Warn("nginx reconciliation failed", "error", err)
			}
		}()
	}
	s.recordAudit(ctx, actor, "proxy.nginx.setup", "nginx", core.AuditSuccess, map[string]any{
		"enabled": settings.Enabled, "tls_mode": settings.TLSMode, "previous_enabled": previous.Enabled, "previous_tls_mode": previous.TLSMode,
	})
	return s.nginxStatus(ctx), nil
}

func (s *NetworkService) persistNginxSettings(ctx context.Context, settings core.NginxSettings) error {
	// Publish enabled last, after all TLS values are stored.
	values := [][2]string{{settingNginxTLSMode, string(settings.TLSMode)}, {settingNginxEmail, settings.CertbotEmail},
		{settingNginxCert, settings.WildcardCertPath}, {settingNginxKey, settings.WildcardKeyPath}, {settingNginxEnabled, strconv.FormatBool(settings.Enabled)}}
	for _, pair := range values {
		if err := s.repo.UpsertSystemSetting(ctx, pair[0], pair[1], time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			return fmt.Errorf("persist %s: %w", pair[0], err)
		}
	}
	return nil
}

func (s *NetworkService) NginxStatus(ctx context.Context) NginxStatusView {
	return s.nginxStatus(ctx)
}

func (s *NetworkService) nginxStatus(ctx context.Context) NginxStatusView {
	settings := s.loadNginxSettings(ctx)
	s.nginxProbeMu.RLock()
	probe := s.nginxProbe
	s.nginxProbeMu.RUnlock()
	view := NginxStatusView{Enabled: settings.Enabled, TLSMode: settings.TLSMode, CertbotEmail: settings.CertbotEmail,
		CertbotFound: probe.CertbotFound, NginxVersion: probe.NginxVersion}
	if s.nginxMgr != nil {
		view.NginxBridgeStatus = s.nginxMgr.Status(ctx)
	}
	view.Supported = s.goos == "linux"
	if view.ManagedSites == nil {
		view.ManagedSites = []string{}
	}
	if view.Supported && !view.BridgeInstalled {
		view.BootstrapHint = "sudo bash setup-nginx-bridge.sh"
	}
	return view
}

func (s *NetworkService) GetProxyStatus(ctx context.Context) ProxyStatusView {
	view := ProxyStatusView{Nginx: s.NginxStatus(ctx)}
	if s.caddyMgr != nil {
		status := s.caddyMgr.Status(ctx)
		view.CaddyRunning = status.Running
		view.CaddyProxyAddr = status.ProxyAddr
		view.CaddyRouteCount = status.RouteCount
	}
	return view
}

func (s *NetworkService) nginxDomains(ctx context.Context) ([]core.DomainBinding, error) {
	all, err := s.repo.ListAllApplicationDomains(ctx)
	if err != nil {
		return nil, err
	}
	var domains []core.DomainBinding
	for _, domain := range all {
		if domain.ExposeMode == core.ExposeNginxHTTPS {
			domains = append(domains, domain)
		}
	}
	return domains, nil
}

func nginxHostnames(domains []core.DomainBinding) []string {
	hostnames := make([]string, 0, len(domains))
	for _, domain := range domains {
		hostnames = append(hostnames, domain.Hostname)
	}
	sort.Strings(hostnames)
	return hostnames
}

// ReconcileNginx restores managed vhosts on daemon startup using persisted settings.
func (s *NetworkService) ReconcileNginx(ctx context.Context) error {
	s.nginxMu.Lock()
	defer s.nginxMu.Unlock()
	settings := s.loadNginxSettings(ctx)
	if !settings.Enabled {
		return nil
	}
	if s.nginxMgr == nil {
		return fmt.Errorf("%w: nginx bridge unavailable", core.ErrConflict)
	}
	domains, err := s.nginxDomains(ctx)
	if err != nil {
		return err
	}
	return s.reconcileNginx(ctx, domains, settings)
}

func (s *NetworkService) reconcileNginx(ctx context.Context, domains []core.DomainBinding, settings core.NginxSettings) error {
	failures, reconcileErr := s.nginxMgr.Reconcile(ctx, nginxHostnames(domains), settings)
	// Persist the outcome even if the helper exhausted the operation deadline.
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	result := reconcileErr
	for _, domain := range domains {
		err := failures[domain.Hostname]
		if err == nil {
			err = reconcileErr
		}
		domain.LastError = ""
		domain.TunnelRouteStatus = core.TunnelRouteActive
		domain.TLSVerified = settings.TLSMode != core.NginxTLSNone
		if err != nil {
			domain.LastError = err.Error()
			domain.TunnelRouteStatus = core.TunnelRouteError
			domain.TLSVerified = false
			result = errors.Join(result, err)
		}
		domain.UpdatedAt = time.Now().UTC()
		_, updateErr := s.repo.UpdateApplicationDomain(persistCtx, domain)
		result = errors.Join(result, updateErr)
	}
	return result
}

func (s *NetworkService) goDaddyCredentials(ctx context.Context) (string, string) {
	if s.envSvc == nil {
		return "", ""
	}
	key, _ := s.envSvc.GetSystemSecret(ctx, secretGoDaddyKey)
	secret, _ := s.envSvc.GetSystemSecret(ctx, secretGoDaddySecret)
	return key, secret
}
