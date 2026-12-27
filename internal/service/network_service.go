package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/dns/cloudflare"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/dns/godaddy"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/process"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/proxy/caddy"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/tunnel"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

const (
	settingCFAccountID    = "cloudflare_account_id"
	settingCFTunnelID     = "cloudflare_tunnel_id"
	settingCFTunnelName   = "cloudflare_tunnel_name"
	settingDirectPublicIP = "direct_public_ip"
	secretCFAPIToken      = "cloudflare_api_token"
	secretCFTunnelToken   = "cloudflare_tunnel_token"
	secretGoDaddyKey      = "godaddy_api_key"
	secretGoDaddySecret   = "godaddy_api_secret"
)

type DomainRepository interface {
	CreateApplicationDomain(ctx context.Context, d core.DomainBinding) (core.DomainBinding, error)
	GetApplicationDomainByHostname(ctx context.Context, hostname string) (core.DomainBinding, error)
	ListAllApplicationDomains(ctx context.Context) ([]core.DomainBinding, error)
	ListApplicationDomainsByApp(ctx context.Context, appID string) ([]core.DomainBinding, error)
	UpdateApplicationDomain(ctx context.Context, d core.DomainBinding) (core.DomainBinding, error)
	DeleteApplicationDomainByHostname(ctx context.Context, hostname string) error
	UpsertSystemSetting(ctx context.Context, key, value string, now string) error
	GetSystemSetting(ctx context.Context, key string) (string, error)
}

type TunnelSetupRequest struct {
	AccountID  string
	APIToken   string
	TunnelName string
	TunnelID   string // Optional: attach an existing remotely-managed tunnel instead of creating one.
}

type TunnelStatusView struct {
	Configured         bool
	AccountID          string
	TunnelID           string
	TunnelName         string
	RemoteStatus       string
	Connections        int
	CloudflaredRunning bool
	CloudflaredPID     int
	CaddyRunning       bool
	CaddyProxyAddr     string
	CaddyRouteCount    int
}

type GoDaddySetupRequest struct {
	APIKey    string
	APISecret string
	PublicIP  string
}

type GoDaddyStatusView struct {
	APIConfigured bool
	PublicIP      string
	DetectedIP    string
}

type NetworkService struct {
	nginxMgr             NginxManager
	nginxAllowedCertDirs []string
	goos                 string
	nginxMu              sync.Mutex
	nginxProbe           core.NginxProbeResult
	nginxProbeMu         sync.RWMutex
	apps                 *ApplicationService
	envSvc               *EnvService
	repo                 DomainRepository
	procMgr              *process.Manager
	caddyMgr             *caddy.Manager
	tunnelMgr            *tunnel.Manager
	cfFactory            func(apiToken string) *cloudflare.Client
	gdFactory            func(apiKey, apiSecret string) *godaddy.Client
	audit                AuditRecorder
	logger               *slog.Logger

	mu            sync.Mutex
	extraRoutes   []caddy.Route // Reserved for Phase 4 webhook ingress route
	overridePorts map[string]int
}

type NetworkServiceConfig struct {
	Nginx                NginxManager
	NginxAllowedCertDirs []string
	GOOS                 string
	Apps                 *ApplicationService
	EnvService           *EnvService
	Repo                 DomainRepository
	ProcManager          *process.Manager
	CaddyManager         *caddy.Manager
	TunnelManager        *tunnel.Manager
	CFFactory            func(apiToken string) *cloudflare.Client
	GDFactory            func(apiKey, apiSecret string) *godaddy.Client
	Audit                AuditRecorder
	Logger               *slog.Logger
}

func NewNetworkService(cfg NetworkServiceConfig) *NetworkService {
	if cfg.GOOS == "" {
		cfg.GOOS = runtime.GOOS
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	cfFactory := cfg.CFFactory
	if cfFactory == nil {
		cfFactory = cloudflare.NewClient
	}
	gdFactory := cfg.GDFactory
	if gdFactory == nil {
		gdFactory = godaddy.NewClient
	}
	return &NetworkService{
		nginxMgr:             cfg.Nginx,
		nginxAllowedCertDirs: append([]string(nil), cfg.NginxAllowedCertDirs...),
		goos:                 cfg.GOOS,
		apps:                 cfg.Apps,
		envSvc:               cfg.EnvService,
		repo:                 cfg.Repo,
		procMgr:              cfg.ProcManager,
		caddyMgr:             cfg.CaddyManager,
		tunnelMgr:            cfg.TunnelManager,
		cfFactory:            cfFactory,
		gdFactory:            gdFactory,
		audit:                cfg.Audit,
		logger:               logger,
		overridePorts:        make(map[string]int),
	}
}

// SetupTunnel validates the Cloudflare scoped token, creates or attaches a remotely-managed
// tunnel, persists encrypted credentials, and starts Caddy + cloudflared.
func (s *NetworkService) SetupTunnel(ctx context.Context, actor string, req TunnelSetupRequest) (TunnelStatusView, error) {
	req.AccountID = strings.TrimSpace(req.AccountID)
	req.APIToken = strings.TrimSpace(req.APIToken)
	req.TunnelName = strings.TrimSpace(req.TunnelName)
	req.TunnelID = strings.TrimSpace(req.TunnelID)

	if req.AccountID == "" {
		return TunnelStatusView{}, core.NewValidationError("account_id", "Cloudflare account_id is required")
	}
	if req.APIToken == "" {
		return TunnelStatusView{}, core.NewValidationError("api_token", "Cloudflare scoped api_token is required")
	}
	if req.TunnelName == "" {
		req.TunnelName = "orbix-deploy"
	}

	cf := s.cfFactory(req.APIToken)
	if err := cf.VerifyToken(ctx); err != nil {
		return TunnelStatusView{}, fmt.Errorf("%w: cloudflare API token verification failed: %v", core.ErrValidation, err)
	}

	var tunnelID, tunnelName, tunnelToken string
	if req.TunnelID != "" {
		info, err := cf.GetTunnel(ctx, req.AccountID, req.TunnelID)
		if err != nil {
			return TunnelStatusView{}, fmt.Errorf("fetch existing tunnel %s: %w", req.TunnelID, err)
		}
		tok, err := cf.GetTunnelToken(ctx, req.AccountID, req.TunnelID)
		if err != nil {
			return TunnelStatusView{}, fmt.Errorf("fetch tunnel token for %s: %w", req.TunnelID, err)
		}
		tunnelID = info.ID
		tunnelName = info.Name
		tunnelToken = tok
	} else {
		created, err := cf.CreateTunnel(ctx, req.AccountID, req.TunnelName)
		if err != nil {
			return TunnelStatusView{}, fmt.Errorf("create cloudflare tunnel: %w", err)
		}
		tunnelID = created.ID
		tunnelName = created.Name
		tunnelToken = created.Token
		if tunnelToken == "" {
			tok, err := cf.GetTunnelToken(ctx, req.AccountID, tunnelID)
			if err != nil {
				return TunnelStatusView{}, fmt.Errorf("fetch created tunnel token: %w", err)
			}
			tunnelToken = tok
		}
	}

	// Persist secrets encrypted at rest (never plaintext in SQLite).
	if err := s.envSvc.SetSystemSecret(ctx, actor, secretCFAPIToken, "cloudflare", req.APIToken); err != nil {
		return TunnelStatusView{}, err
	}
	if err := s.envSvc.SetSystemSecret(ctx, actor, secretCFTunnelToken, "cloudflare", tunnelToken); err != nil {
		return TunnelStatusView{}, err
	}

	nowStr := time.Now().UTC().Format(time.RFC3339Nano)
	_ = s.repo.UpsertSystemSetting(ctx, settingCFAccountID, req.AccountID, nowStr)
	_ = s.repo.UpsertSystemSetting(ctx, settingCFTunnelID, tunnelID, nowStr)
	_ = s.repo.UpsertSystemSetting(ctx, settingCFTunnelName, tunnelName, nowStr)

	// Start Caddy and cloudflared.
	if s.caddyMgr != nil {
		if err := s.caddyMgr.EnsureStarted(ctx); err != nil {
			return TunnelStatusView{}, err
		}
	}
	if s.tunnelMgr != nil {
		if err := s.tunnelMgr.Start(ctx, tunnelToken); err != nil {
			return TunnelStatusView{}, err
		}
	}

	// Push existing managed hostnames (if any) to Cloudflare Tunnel ingress.
	_ = s.syncTunnelIngress(ctx, cf, req.AccountID, tunnelID)

	s.recordAudit(ctx, actor, "tunnel.setup", tunnelID, core.AuditSuccess, map[string]any{
		"account_id":  req.AccountID,
		"tunnel_name": tunnelName,
	})
	return s.TunnelStatus(ctx), nil
}

// StartConfiguredTunnelOnBoot automatically restarts Caddy and cloudflared if previously configured,
// retrying with backoff so transient early-boot network/port issues do not leave routes down.
func (s *NetworkService) StartConfiguredTunnelOnBoot(ctx context.Context) {
	go func() {
		retryDelays := []time.Duration{10 * time.Second, 30 * time.Second, 60 * time.Second}
		for attempt := 0; attempt <= len(retryDelays); attempt++ {
			if ctx.Err() != nil {
				return
			}
			needsRetry := false
			domains, err := s.repo.ListAllApplicationDomains(ctx)
			if err == nil && len(domains) > 0 && s.caddyMgr != nil {
				if serr := s.SyncCaddyRoutes(ctx); serr != nil {
					needsRetry = true
					s.logger.Warn("failed to restore caddy routes on boot", slog.String("error", serr.Error()))
				}
			}
			if s.tunnelMgr != nil && !s.tunnelMgr.Status().Running {
				if tok, err := s.envSvc.GetSystemSecret(ctx, secretCFTunnelToken); err == nil && tok != "" {
					if s.caddyMgr != nil {
						_ = s.caddyMgr.EnsureStarted(ctx)
					}
					if terr := s.tunnelMgr.Start(ctx, tok); terr != nil {
						needsRetry = true
						s.logger.Warn("failed to restart cloudflared on boot", slog.String("error", terr.Error()))
					}
				}
			}
			if !needsRetry || attempt >= len(retryDelays) {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(retryDelays[attempt]):
			}
		}
	}()
}

func (s *NetworkService) TunnelStatus(ctx context.Context) TunnelStatusView {
	accountID, _ := s.repo.GetSystemSetting(ctx, settingCFAccountID)
	tunnelID, _ := s.repo.GetSystemSetting(ctx, settingCFTunnelID)
	tunnelName, _ := s.repo.GetSystemSetting(ctx, settingCFTunnelName)

	view := TunnelStatusView{
		Configured: accountID != "" && tunnelID != "",
		AccountID:  accountID,
		TunnelID:   tunnelID,
		TunnelName: tunnelName,
	}

	if s.caddyMgr != nil {
		cs := s.caddyMgr.Status(ctx)
		view.CaddyRunning = cs.Running
		view.CaddyProxyAddr = cs.ProxyAddr
		view.CaddyRouteCount = cs.RouteCount
	}
	if s.tunnelMgr != nil {
		ts := s.tunnelMgr.Status()
		view.CloudflaredRunning = ts.Running
		view.CloudflaredPID = ts.PID
	}

	if view.Configured {
		if apiTok, err := s.envSvc.GetSystemSecret(ctx, secretCFAPIToken); err == nil && apiTok != "" {
			cf := s.cfFactory(apiTok)
			if info, err := cf.GetTunnel(ctx, accountID, tunnelID); err == nil {
				view.RemoteStatus = info.Status
				view.Connections = len(info.Connections)
			}
		}
	}

	return view
}

// SetupGoDaddy stores optional encrypted GoDaddy DNS API credentials and/or the
// server's public IPv4 address for Direct HTTPS (:80/:443 Let's Encrypt) publishing.
func (s *NetworkService) SetupGoDaddy(ctx context.Context, actor string, req GoDaddySetupRequest) (GoDaddyStatusView, error) {
	req.APIKey = strings.TrimSpace(req.APIKey)
	req.APISecret = strings.TrimSpace(req.APISecret)
	req.PublicIP = strings.TrimSpace(req.PublicIP)

	if (req.APIKey != "") != (req.APISecret != "") {
		return GoDaddyStatusView{}, core.NewValidationError("api_key", "both api_key and api_secret must be provided together")
	}
	if req.APIKey != "" {
		gd := s.gdFactory(req.APIKey, req.APISecret)
		if err := gd.VerifyCredentials(ctx); err != nil {
			return GoDaddyStatusView{}, fmt.Errorf("%w: GoDaddy API verification failed: %v", core.ErrValidation, err)
		}
		if err := s.envSvc.SetSystemSecret(ctx, actor, secretGoDaddyKey, "godaddy", req.APIKey); err != nil {
			return GoDaddyStatusView{}, err
		}
		if err := s.envSvc.SetSystemSecret(ctx, actor, secretGoDaddySecret, "godaddy", req.APISecret); err != nil {
			return GoDaddyStatusView{}, err
		}
	}

	if req.PublicIP == "" {
		if ip, err := godaddy.DetectPublicIP(ctx); err == nil {
			req.PublicIP = ip
		}
	}
	if req.PublicIP != "" {
		nowStr := time.Now().UTC().Format(time.RFC3339Nano)
		_ = s.repo.UpsertSystemSetting(ctx, settingDirectPublicIP, req.PublicIP, nowStr)
	}

	s.recordAudit(ctx, actor, "dns.godaddy.setup", "godaddy", core.AuditSuccess, map[string]any{
		"api_configured": req.APIKey != "",
		"public_ip":      req.PublicIP,
	})
	return s.GoDaddyStatus(ctx), nil
}

func (s *NetworkService) GoDaddyStatus(ctx context.Context) GoDaddyStatusView {
	apiKey, _ := s.envSvc.GetSystemSecret(ctx, secretGoDaddyKey)
	apiSec, _ := s.envSvc.GetSystemSecret(ctx, secretGoDaddySecret)
	publicIP, _ := s.repo.GetSystemSetting(ctx, settingDirectPublicIP)
	detected, _ := godaddy.DetectPublicIP(ctx)
	if publicIP == "" {
		publicIP = detected
	}
	return GoDaddyStatusView{
		APIConfigured: apiKey != "" && apiSec != "",
		PublicIP:      publicIP,
		DetectedIP:    detected,
	}
}

// AddDomain attaches a hostname to an application using cloudflare_tunnel, direct_https (GoDaddy/any DNS), or local_only.
func (s *NetworkService) AddDomain(ctx context.Context, actor, appIDOrName, rawHostname string, localOnly bool) (core.DomainBinding, error) {
	mode := core.ExposeCloudflareTunnel
	if localOnly {
		mode = core.ExposeLocalOnly
	}
	return s.AddDomainWithMode(ctx, actor, appIDOrName, rawHostname, mode)
}

func (s *NetworkService) AddDomainWithMode(ctx context.Context, actor, appIDOrName, rawHostname string, mode core.ExposeMode) (core.DomainBinding, error) {
	s.nginxMu.Lock()
	defer s.nginxMu.Unlock()
	if mode == "" {
		mode = core.ExposeCloudflareTunnel
	}
	switch mode {
	case core.ExposeCloudflareTunnel, core.ExposeDirectHTTPS, core.ExposeLocalOnly, core.ExposeNginxHTTPS:
	default:
		return core.DomainBinding{}, core.NewValidationError("expose_mode", "must be one of: cloudflare_tunnel, direct_https, nginx_https, local_only")
	}
	if mode == core.ExposeNginxHTTPS && (s.nginxMgr == nil || !s.loadNginxSettings(ctx).Enabled) {
		return core.DomainBinding{}, fmt.Errorf("%w: nginx integration is not enabled — run the Linux bridge setup once, then enable it in Settings › Proxy or with 'orbix proxy nginx configure --enable'", core.ErrConflict)
	}

	hostname, err := core.NormalizeAndValidateHostname(rawHostname)
	if err != nil {
		return core.DomainBinding{}, err
	}
	app, err := s.apps.Get(ctx, appIDOrName)
	if err != nil {
		return core.DomainBinding{}, err
	}

	now := time.Now().UTC()
	binding := core.DomainBinding{
		ID:                uuid.NewString(),
		AppID:             app.ID,
		Hostname:          hostname,
		ExposeMode:        mode,
		TunnelRouteStatus: core.TunnelRoutePending,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if mode == core.ExposeLocalOnly {
		binding.TunnelRouteStatus = core.TunnelRouteLocalOnly
	}

	var cf *cloudflare.Client
	var accountID, tunnelID string
	if mode == core.ExposeCloudflareTunnel {
		accountID, _ = s.repo.GetSystemSetting(ctx, settingCFAccountID)
		tunnelID, _ = s.repo.GetSystemSetting(ctx, settingCFTunnelID)
		apiTok, tokErr := s.envSvc.GetSystemSecret(ctx, secretCFAPIToken)
		if accountID == "" || tunnelID == "" || tokErr != nil || apiTok == "" {
			return core.DomainBinding{}, fmt.Errorf("%w: cloudflare tunnel is not configured (run 'orbix tunnel setup', or choose mode 'direct_https' for GoDaddy/external DNS or 'local_only')", core.ErrConflict)
		}
		cf = s.cfFactory(apiTok)
	}

	created, err := s.repo.CreateApplicationDomain(ctx, binding)
	if err != nil {
		return core.DomainBinding{}, err
	}

	switch mode {
	case core.ExposeCloudflareTunnel:
		zone, err := cf.FindZoneForHostname(ctx, hostname)
		if err != nil {
			_ = s.repo.DeleteApplicationDomainByHostname(ctx, hostname)
			return core.DomainBinding{}, err
		}
		target := tunnelID + ".cfargotunnel.com"
		rec, err := cf.EnsureManagedCNAME(ctx, zone.ID, hostname, target)
		if err != nil {
			_ = s.repo.DeleteApplicationDomainByHostname(ctx, hostname)
			return core.DomainBinding{}, err
		}

		created.DNSProvider = "cloudflare"
		created.CloudflareZoneID = zone.ID
		created.CloudflareRecordID = rec.ID
		created.TunnelRouteStatus = core.TunnelRouteActive
		created.TLSVerified = true
		created.UpdatedAt = time.Now().UTC()
		created, err = s.repo.UpdateApplicationDomain(ctx, created)
		if err != nil {
			_ = cf.DeleteManagedRecord(ctx, zone.ID, rec.ID)
			_ = s.repo.DeleteApplicationDomainByHostname(ctx, hostname)
			return core.DomainBinding{}, err
		}

		if err := s.syncTunnelIngress(ctx, cf, accountID, tunnelID); err != nil {
			_ = cf.DeleteManagedRecord(ctx, zone.ID, rec.ID)
			_ = s.repo.DeleteApplicationDomainByHostname(ctx, hostname)
			return core.DomainBinding{}, fmt.Errorf("update cloudflare tunnel ingress: %w", err)
		}

	case core.ExposeDirectHTTPS, core.ExposeNginxHTTPS:
		gdKey, gdSec := s.goDaddyCredentials(ctx)
		publicIP, _ := s.repo.GetSystemSetting(ctx, settingDirectPublicIP)
		if publicIP == "" && (mode == core.ExposeDirectHTTPS || (gdKey != "" && gdSec != "")) {
			if detected, derr := godaddy.DetectPublicIP(ctx); derr == nil {
				publicIP = detected
			}
		}
		created.PublicIP = publicIP
		created.DNSProvider = "manual"

		if gdKey != "" && gdSec != "" && publicIP != "" {
			gd := s.gdFactory(gdKey, gdSec)
			rootDomain, recordName, err := gd.ResolveDomainSplit(ctx, hostname)
			if err != nil {
				_ = s.repo.DeleteApplicationDomainByHostname(ctx, hostname)
				return core.DomainBinding{}, err
			}
			if err := gd.EnsureARecord(ctx, rootDomain, recordName, publicIP); err != nil {
				_ = s.repo.DeleteApplicationDomainByHostname(ctx, hostname)
				return core.DomainBinding{}, err
			}
			created.DNSProvider = "godaddy"
			created.CloudflareZoneID = rootDomain   // Stores GoDaddy root domain for safe managed cleanup
			created.CloudflareRecordID = recordName // Stores GoDaddy relative record name for safe cleanup
		}

		created.TunnelRouteStatus = core.TunnelRouteActive
		created.TLSVerified = true
		if mode == core.ExposeNginxHTTPS {
			settings := s.loadNginxSettings(ctx)
			created.TLSVerified = settings.TLSMode != core.NginxTLSNone
			if siteErr := s.nginxMgr.EnsureSite(ctx, hostname, settings); siteErr != nil {
				if errors.Is(siteErr, core.ErrNginxSiteConflict) {
					// The existing Nginx site may depend on this server's A record.
					// EnsureARecord is idempotent; never delete DNS on a collision.
					cleanupErr := s.repo.DeleteApplicationDomainByHostname(ctx, hostname)
					return core.DomainBinding{}, errors.Join(siteErr, cleanupErr)
				}
				created.TunnelRouteStatus = core.TunnelRouteError
				created.TLSVerified = false
				created.LastError = siteErr.Error()
			}
		}
		created.UpdatedAt = time.Now().UTC()
		created, err = s.repo.UpdateApplicationDomain(ctx, created)
		if err != nil {
			_ = s.repo.DeleteApplicationDomainByHostname(ctx, hostname)
			return core.DomainBinding{}, err
		}
	}

	if s.caddyMgr != nil {
		if err := s.SyncCaddyRoutes(ctx); err != nil {
			s.logger.Warn("domain registered but caddy sync returned error", slog.String("hostname", hostname), slog.String("error", err.Error()))
			if created.LastError != "" {
				created.LastError += "; " + err.Error()
			} else {
				created.LastError = err.Error()
			}
			if mode == core.ExposeNginxHTTPS {
				created.TunnelRouteStatus = core.TunnelRouteError
			}
			created, _ = s.repo.UpdateApplicationDomain(ctx, created)
		}
	}

	s.recordAudit(ctx, actor, "domain.add", created.ID, core.AuditSuccess, map[string]any{
		"app":          app.Name,
		"hostname":     hostname,
		"expose_mode":  mode,
		"dns_provider": created.DNSProvider,
	})
	return created, nil
}

func (s *NetworkService) ListDomains(ctx context.Context, appIDOrName string) ([]core.DomainBinding, error) {
	if strings.TrimSpace(appIDOrName) == "" {
		return s.repo.ListAllApplicationDomains(ctx)
	}
	app, err := s.apps.Get(ctx, appIDOrName)
	if err != nil {
		return nil, err
	}
	return s.repo.ListApplicationDomainsByApp(ctx, app.ID)
}

func (s *NetworkService) RemoveDomain(ctx context.Context, actor, rawHostname string) error {
	s.nginxMu.Lock()
	defer s.nginxMu.Unlock()
	hostname, err := core.NormalizeAndValidateHostname(rawHostname)
	if err != nil {
		return err
	}
	binding, err := s.repo.GetApplicationDomainByHostname(ctx, hostname)
	if err != nil {
		return err
	}

	if binding.ExposeMode == core.ExposeNginxHTTPS {
		if s.nginxMgr == nil {
			return fmt.Errorf("%w: nginx bridge unavailable; restore the bridge before removing %s", core.ErrConflict, hostname)
		}
		if err := s.nginxMgr.RemoveSite(ctx, hostname); err != nil {
			return err
		}
	}
	// Delete ONLY the Orbix-managed external DNS record (Cloudflare CNAME or GoDaddy A record).
	if binding.DNSProvider == "godaddy" && binding.CloudflareZoneID != "" && binding.CloudflareRecordID != "" {
		gdKey, _ := s.envSvc.GetSystemSecret(ctx, secretGoDaddyKey)
		gdSec, _ := s.envSvc.GetSystemSecret(ctx, secretGoDaddySecret)
		if gdKey != "" && gdSec != "" {
			gd := s.gdFactory(gdKey, gdSec)
			if derr := gd.DeleteARecord(ctx, binding.CloudflareZoneID, binding.CloudflareRecordID); derr != nil {
				return fmt.Errorf("delete managed GoDaddy A record: %w", derr)
			}
		}
	} else if (binding.DNSProvider == "" || binding.DNSProvider == "cloudflare") && binding.CloudflareZoneID != "" && binding.CloudflareRecordID != "" {
		if apiTok, err := s.envSvc.GetSystemSecret(ctx, secretCFAPIToken); err == nil && apiTok != "" {
			cf := s.cfFactory(apiTok)
			if derr := cf.DeleteManagedRecord(ctx, binding.CloudflareZoneID, binding.CloudflareRecordID); derr != nil {
				return fmt.Errorf("delete managed cloudflare DNS record: %w", derr)
			}
		}
	}

	if err := s.repo.DeleteApplicationDomainByHostname(ctx, hostname); err != nil {
		return err
	}

	// Update Cloudflare Tunnel ingress if configured.
	accountID, _ := s.repo.GetSystemSetting(ctx, settingCFAccountID)
	tunnelID, _ := s.repo.GetSystemSetting(ctx, settingCFTunnelID)
	if accountID != "" && tunnelID != "" {
		if apiTok, err := s.envSvc.GetSystemSecret(ctx, secretCFAPIToken); err == nil && apiTok != "" {
			_ = s.syncTunnelIngress(ctx, s.cfFactory(apiTok), accountID, tunnelID)
		}
	}

	if s.caddyMgr != nil && s.caddyMgr.Status(ctx).Running {
		_ = s.SyncCaddyRoutes(ctx)
	}

	s.recordAudit(ctx, actor, "domain.remove", binding.ID, core.AuditSuccess, map[string]any{"hostname": hostname})
	return nil
}

// UpdateAppUpstream implements service.ProxyUpdater so DeploymentService atomically
// updates Caddy routes during promotion BEFORE stopping the old release!
func (s *NetworkService) UpdateAppUpstream(ctx context.Context, appID string, port int) error {
	if s.caddyMgr == nil {
		return nil
	}
	domains, err := s.repo.ListApplicationDomainsByApp(ctx, appID)
	if err != nil {
		return err
	}
	if len(domains) == 0 && !s.caddyMgr.Status(ctx).Running {
		return nil
	}

	s.mu.Lock()
	s.overridePorts[appID] = port
	s.mu.Unlock()

	err = s.SyncCaddyRoutes(ctx)

	s.mu.Lock()
	delete(s.overridePorts, appID)
	s.mu.Unlock()
	return err
}

// SyncCaddyRoutes rebuilds the full Caddy route table from SQLite domains + live Process Manager ports.
func (s *NetworkService) SyncCaddyRoutes(ctx context.Context) error {
	if s.caddyMgr == nil {
		return nil
	}
	domains, err := s.repo.ListAllApplicationDomains(ctx)
	if err != nil {
		return err
	}

	s.mu.Lock()
	overrides := make(map[string]int, len(s.overridePorts))
	for k, v := range s.overridePorts {
		overrides[k] = v
	}
	extras := append([]caddy.Route(nil), s.extraRoutes...)
	s.mu.Unlock()

	routes := make([]caddy.Route, 0, len(domains)+len(extras))
	routes = append(routes, extras...)

	for _, d := range domains {
		port := overrides[d.AppID]
		if port == 0 && s.procMgr != nil {
			if inst, ok := s.procMgr.ActiveInstance(d.AppID); ok && inst.Status == core.ProcessRunning && inst.Port > 0 {
				port = inst.Port
			}
		}
		if port > 0 {
			routes = append(routes, caddy.Route{
				Hostname:    d.Hostname,
				Upstream:    fmt.Sprintf("127.0.0.1:%d", port),
				DirectHTTPS: d.ExposeMode == core.ExposeDirectHTTPS,
			})
		}
	}

	return s.caddyMgr.ApplyRoutes(ctx, routes)
}

// settingWebhookIngressHosts persists the public hostnames that expose /webhooks/* so the
// Caddy ingress routes survive daemon restarts. Value: JSON array of normalized hostnames.
const settingWebhookIngressHosts = "webhook_ingress_hostnames"

// SetWebhookIngressRoute exposes ONLY /webhooks/* on Caddy routed strictly to the
// isolated Webhook Ingress loopback listener (never the Admin API, per ADR-0003).
// The hostname is persisted and added to any previously configured ones (several apps or
// hostnames can share the single webhook listener; the app is selected by URL path).
func (s *NetworkService) SetWebhookIngressRoute(ctx context.Context, hostname, webhookUpstream string) error {
	hosts, err := s.loadWebhookIngressHosts(ctx)
	if err != nil {
		return err
	}
	if !slices.Contains(hosts, hostname) {
		hosts = append(hosts, hostname)
		raw, err := json.Marshal(hosts)
		if err != nil {
			return fmt.Errorf("encode webhook ingress hostnames: %w", err)
		}
		if err := s.repo.UpsertSystemSetting(ctx, settingWebhookIngressHosts, string(raw), time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			return fmt.Errorf("persist webhook ingress hostnames: %w", err)
		}
	}
	s.setWebhookExtraRoutes(hosts, webhookUpstream)

	if s.caddyMgr == nil {
		return nil
	}
	return s.SyncCaddyRoutes(ctx)
}

// RestoreWebhookIngressRoutes reloads persisted webhook hostnames into the in-memory route
// table. Call on boot before the first SyncCaddyRoutes; it does not sync Caddy itself.
func (s *NetworkService) RestoreWebhookIngressRoutes(ctx context.Context, webhookUpstream string) error {
	hosts, err := s.loadWebhookIngressHosts(ctx)
	if err != nil {
		return err
	}
	s.setWebhookExtraRoutes(hosts, webhookUpstream)
	return nil
}

func (s *NetworkService) loadWebhookIngressHosts(ctx context.Context) ([]string, error) {
	raw, err := s.repo.GetSystemSetting(ctx, settingWebhookIngressHosts)
	if err != nil {
		if errors.Is(err, core.ErrNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("load webhook ingress hostnames: %w", err)
	}
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var hosts []string
	if err := json.Unmarshal([]byte(raw), &hosts); err != nil {
		return nil, fmt.Errorf("decode webhook ingress hostnames: %w", err)
	}
	return hosts, nil
}

func (s *NetworkService) setWebhookExtraRoutes(hosts []string, webhookUpstream string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	filtered := make([]caddy.Route, 0, len(s.extraRoutes)+len(hosts))
	for _, r := range s.extraRoutes {
		if r.PathPrefix != "/webhooks/*" {
			filtered = append(filtered, r)
		}
	}
	for _, h := range hosts {
		filtered = append(filtered, caddy.Route{
			Hostname:   h,
			PathPrefix: "/webhooks/*",
			Upstream:   webhookUpstream,
		})
	}
	s.extraRoutes = filtered
}

func (s *NetworkService) syncTunnelIngress(ctx context.Context, cf *cloudflare.Client, accountID, tunnelID string) error {
	domains, err := s.repo.ListAllApplicationDomains(ctx)
	if err != nil {
		return err
	}
	var hostnames []string
	for _, d := range domains {
		if d.ExposeMode == core.ExposeCloudflareTunnel || (d.ExposeMode == "" && d.TunnelRouteStatus != core.TunnelRouteLocalOnly) {
			hostnames = append(hostnames, d.Hostname)
		}
	}
	proxyURL := "http://" + caddy.DefaultProxyAddr
	if s.caddyMgr != nil {
		proxyURL = s.caddyMgr.ProxyURL()
	}
	return cf.UpdateTunnelIngress(ctx, accountID, tunnelID, hostnames, proxyURL)
}

func (s *NetworkService) recordAudit(ctx context.Context, actor, action, resourceID string, outcome core.AuditOutcome, meta map[string]any) {
	if s.audit == nil {
		return
	}
	if actor == "" {
		actor = "api"
	}
	raw, _ := json.Marshal(meta)
	_ = s.audit.InsertAuditEvent(ctx, core.AuditEvent{
		ID:           uuid.NewString(),
		Actor:        actor,
		Action:       action,
		ResourceType: "network",
		ResourceID:   resourceID,
		Outcome:      outcome,
		MetadataJSON: string(raw),
		CreatedAt:    time.Now().UTC(),
	})
}

func IsConflictError(err error) bool {
	return errors.Is(err, core.ErrConflict)
}
