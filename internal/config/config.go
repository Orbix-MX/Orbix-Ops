package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const (
	DefaultAdminAddr          = "127.0.0.1:9090"
	DefaultWebhookAddr        = "127.0.0.1:9091"
	DefaultWebAddr            = "127.0.0.1:9092"
	DefaultMCPAddr            = "127.0.0.1:9093"
	DefaultWebUsername        = "admin"
	DefaultWebSessionTTLHours = 12
	DefaultCaddyAdminAddr     = "127.0.0.1:2019"
	DefaultCaddyProxyAddr     = "127.0.0.1:20180"
	DefaultLogLevel           = "info"
	EnvDataDir                = "ORBIX_DATA_DIR"
	EnvAdminAddr              = "ORBIX_ADMIN_ADDR"
	EnvAdminToken             = "ORBIX_ADMIN_TOKEN"
	EnvWebEnabled             = "ORBIX_WEB_ENABLED"
	EnvWebAddr                = "ORBIX_WEB_ADDR"
	EnvWebUsername            = "ORBIX_WEB_USERNAME"
	EnvWebPasswordHash        = "ORBIX_WEB_PASSWORD_HASH"
	EnvWebPassword            = "ORBIX_WEB_PASSWORD"
	EnvWebAllowedHosts        = "ORBIX_WEB_ALLOWED_HOSTS"
	EnvWebTrustProxy          = "ORBIX_WEB_TRUST_PROXY"
	EnvMCPEnabled             = "ORBIX_MCP_ENABLED"
	EnvMCPAddr                = "ORBIX_MCP_ADDR"
)

type WebConfig struct {
	Enabled         bool     `json:"enabled"`
	Addr            string   `json:"addr"`
	Username        string   `json:"username,omitempty"`
	PasswordHash    string   `json:"password_hash,omitempty"`
	AllowedHosts    []string `json:"allowed_hosts,omitempty"`
	TrustProxy      bool     `json:"trust_proxy"`
	SessionTTLHours int      `json:"session_ttl_hours,omitempty"`
}

// MCPConfig controls the opt-in read-only MCP listener used by AI agents.
type MCPConfig struct {
	Enabled      bool     `json:"enabled"`
	Addr         string   `json:"addr"`
	AllowedHosts []string `json:"allowed_hosts,omitempty"`
	TrustProxy   bool     `json:"trust_proxy"`
}

// Validate fails closed: a non-loopback bind requires an explicit Host allowlist.
func (m MCPConfig) Validate() error {
	host, port, err := net.SplitHostPort(m.Addr)
	if err != nil {
		return fmt.Errorf("invalid mcp addr %q: %w", m.Addr, err)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 0 || n > 65535 {
		return fmt.Errorf("invalid mcp addr %q: bad port", m.Addr)
	}
	ip := net.ParseIP(host)
	loopback := strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback())
	if !loopback && len(m.AllowedHosts) == 0 {
		return fmt.Errorf("mcp addr %q is not loopback: allowed_hosts is required", m.Addr)
	}
	return nil
}

type Config struct {
	DataDir        string      `json:"data_dir"`
	AdminAddr      string      `json:"admin_addr"`
	WebhookAddr    string      `json:"webhook_addr"`
	CaddyAdminAddr string      `json:"caddy_admin_addr"`
	CaddyProxyAddr string      `json:"caddy_proxy_addr"`
	LogLevel       string      `json:"log_level"`
	Web            WebConfig   `json:"web"`
	MCP            MCPConfig   `json:"mcp"`
	Nginx          NginxConfig `json:"nginx"`
}

// NginxConfig holds the installer-owned paths of the Linux Nginx bridge
// (written by installers/linux/setup-nginx-bridge.sh). It is read-only for the
// Admin API: whether the bridge is enabled and its TLS mode are runtime
// settings stored in SQLite (see core.NginxSettings).
type NginxConfig struct {
	SitesDir        string   `json:"sites_dir"`
	AcmeWebroot     string   `json:"acme_webroot"`
	UpstreamAddr    string   `json:"upstream_addr,omitempty"`
	ReloadMode      string   `json:"reload_mode"`
	TriggerFile     string   `json:"trigger_file"`
	StatusFile      string   `json:"status_file"`
	AllowedCertDirs []string `json:"allowed_cert_dirs"`
}

const (
	NginxReloadSystemdPath = "systemd_path"
	NginxReloadSudo        = "sudo"
	NginxReloadDirect      = "direct"
	// DefaultNginxAcmeWebroot lives outside data_dir: Nginx must read HTTP-01
	// challenges but has no access to /var/lib/orbix.
	DefaultNginxAcmeWebroot = "/var/www/orbix-acme"
)

// DefaultNginxConfig derives bridge paths from dataDir (/var/lib/orbix under systemd).
func DefaultNginxConfig(dataDir string) NginxConfig {
	base := filepath.Join(dataDir, "nginx")
	return NginxConfig{
		SitesDir:        filepath.Join(base, "sites"),
		AcmeWebroot:     DefaultNginxAcmeWebroot,
		ReloadMode:      NginxReloadSystemdPath,
		TriggerFile:     filepath.Join(base, ".reload-request"),
		StatusFile:      filepath.Join(base, ".reload-status.json"),
		AllowedCertDirs: []string{"/etc/letsencrypt/live", "/etc/letsencrypt/archive", "/etc/ssl/orbix"},
	}
}

// EffectiveNginxUpstream returns the address Nginx vhosts proxy to (the Caddy edge by default).
func (c Config) EffectiveNginxUpstream() string {
	if strings.TrimSpace(c.Nginx.UpstreamAddr) != "" {
		return c.Nginx.UpstreamAddr
	}
	return c.CaddyProxyAddr
}

func applyNginxDefaults(n *NginxConfig, dataDir string) {
	def := DefaultNginxConfig(dataDir)
	if strings.TrimSpace(n.SitesDir) == "" {
		n.SitesDir = def.SitesDir
	}
	if strings.TrimSpace(n.AcmeWebroot) == "" {
		n.AcmeWebroot = def.AcmeWebroot
	}
	switch n.ReloadMode {
	case NginxReloadSystemdPath, NginxReloadSudo, NginxReloadDirect:
	default:
		n.ReloadMode = def.ReloadMode
	}
	if strings.TrimSpace(n.TriggerFile) == "" {
		n.TriggerFile = def.TriggerFile
	}
	if strings.TrimSpace(n.StatusFile) == "" {
		n.StatusFile = def.StatusFile
	}
	if len(n.AllowedCertDirs) == 0 {
		n.AllowedCertDirs = def.AllowedCertDirs
	}
}

// DefaultDataDir resolves the platform-appropriate persistent directory.
// Precedence: ORBIX_DATA_DIR env var > platform default.
func DefaultDataDir() (string, error) {
	if env := strings.TrimSpace(os.Getenv(EnvDataDir)); env != "" {
		return filepath.Clean(env), nil
	}

	if runtime.GOOS == "windows" {
		if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
			return filepath.Join(localAppData, "OrbixDeploy"), nil
		}
		if programData := strings.TrimSpace(os.Getenv("ProgramData")); programData != "" {
			return filepath.Join(programData, "OrbixDeploy"), nil
		}
		return filepath.Join(`C:\ProgramData`, "OrbixDeploy"), nil
	}

	// Linux / Unix: use /var/lib/orbix when running as root (systemd), else ~/.orbix.
	if os.Geteuid() == 0 {
		return "/var/lib/orbix", nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".orbix"), nil
}

func Default(dataDir string) Config {
	return Config{
		DataDir:        dataDir,
		AdminAddr:      DefaultAdminAddr,
		WebhookAddr:    DefaultWebhookAddr,
		CaddyAdminAddr: DefaultCaddyAdminAddr,
		CaddyProxyAddr: DefaultCaddyProxyAddr,
		LogLevel:       DefaultLogLevel,
		Web: WebConfig{
			Enabled:         false,
			Addr:            DefaultWebAddr,
			Username:        DefaultWebUsername,
			TrustProxy:      true,
			SessionTTLHours: DefaultWebSessionTTLHours,
		},
		MCP:   MCPConfig{Addr: DefaultMCPAddr},
		Nginx: DefaultNginxConfig(dataDir),
	}
}

func (c Config) ConfigFilePath() string { return filepath.Join(c.DataDir, "config.json") }
func (c Config) TokenFilePath() string  { return filepath.Join(c.DataDir, "admin.token") }
func (c Config) DBPath() string         { return filepath.Join(c.DataDir, "orbix.db") }
func (c Config) ReleasesDir() string    { return filepath.Join(c.DataDir, "releases") }
func (c Config) LogsDir() string        { return filepath.Join(c.DataDir, "logs") }
func (c Config) BinDir() string         { return filepath.Join(c.DataDir, "bin") }

// InitResult summarizes what Init created or verified on disk.
type InitResult struct {
	Config       Config
	ConfigPath   string
	TokenPath    string
	TokenCreated bool
}

// Init creates standard directories, writes config.json if absent, and generates
// a 256-bit Admin API token with restrictive file permissions if absent.
func Init(dataDir string, adminAddr string) (InitResult, error) {
	if dataDir == "" {
		var err error
		dataDir, err = DefaultDataDir()
		if err != nil {
			return InitResult{}, err
		}
	}

	cfg := Default(dataDir)
	if adminAddr != "" {
		cfg.AdminAddr = adminAddr
	}

	// Load existing config if present so init stays idempotent.
	if existing, err := Load(dataDir); err == nil {
		cfg = existing
		if adminAddr != "" {
			cfg.AdminAddr = adminAddr
		}
	}

	dirs := []string{cfg.DataDir, cfg.ReleasesDir(), cfg.LogsDir(), cfg.BinDir()}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return InitResult{}, fmt.Errorf("create directory %s: %w", d, err)
		}
	}

	if err := Save(cfg); err != nil {
		return InitResult{}, err
	}

	tokenCreated := false
	if _, err := os.Stat(cfg.TokenFilePath()); errors.Is(err, os.ErrNotExist) {
		token, err := generateToken()
		if err != nil {
			return InitResult{}, err
		}
		if err := os.WriteFile(cfg.TokenFilePath(), []byte(token+"\n"), 0o600); err != nil {
			return InitResult{}, fmt.Errorf("write admin token: %w", err)
		}
		tokenCreated = true
	}

	return InitResult{
		Config:       cfg,
		ConfigPath:   cfg.ConfigFilePath(),
		TokenPath:    cfg.TokenFilePath(),
		TokenCreated: tokenCreated,
	}, nil
}

func Save(cfg Config) error {
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	if err := os.WriteFile(cfg.ConfigFilePath(), append(raw, '\n'), 0o600); err != nil {
		return fmt.Errorf("write config file: %w", err)
	}
	return nil
}

// Load reads config.json from dataDir, applying defaults and environment overrides.
func Load(dataDir string) (Config, error) {
	if dataDir == "" {
		var err error
		dataDir, err = DefaultDataDir()
		if err != nil {
			return Config{}, err
		}
	}
	cfg := Default(dataDir)

	raw, err := os.ReadFile(cfg.ConfigFilePath())
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return Config{}, fmt.Errorf("read config file: %w", err)
		}
	} else {
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return Config{}, fmt.Errorf("parse config file: %w", err)
		}
	}

	if cfg.DataDir == "" {
		cfg.DataDir = dataDir
	}
	if cfg.AdminAddr == "" {
		cfg.AdminAddr = DefaultAdminAddr
	}
	if cfg.WebhookAddr == "" {
		cfg.WebhookAddr = DefaultWebhookAddr
	}
	if cfg.CaddyAdminAddr == "" {
		cfg.CaddyAdminAddr = DefaultCaddyAdminAddr
	}
	if cfg.CaddyProxyAddr == "" {
		cfg.CaddyProxyAddr = DefaultCaddyProxyAddr
	}
	if cfg.LogLevel == "" {
		cfg.LogLevel = DefaultLogLevel
	}
	if cfg.Web.Addr == "" {
		cfg.Web.Addr = DefaultWebAddr
	}
	if strings.TrimSpace(cfg.Web.Username) == "" {
		cfg.Web.Username = DefaultWebUsername
	}
	if cfg.Web.SessionTTLHours <= 0 {
		cfg.Web.SessionTTLHours = DefaultWebSessionTTLHours
	}
	if strings.TrimSpace(cfg.MCP.Addr) == "" {
		cfg.MCP.Addr = DefaultMCPAddr
	}
	applyNginxDefaults(&cfg.Nginx, cfg.DataDir)
	if envAddr := strings.TrimSpace(os.Getenv(EnvAdminAddr)); envAddr != "" {
		cfg.AdminAddr = envAddr
	}
	if raw := strings.TrimSpace(os.Getenv(EnvWebEnabled)); raw != "" {
		if b, err := strconv.ParseBool(raw); err == nil {
			cfg.Web.Enabled = b
		}
	}
	if raw := strings.TrimSpace(os.Getenv(EnvMCPEnabled)); raw != "" {
		if b, err := strconv.ParseBool(raw); err == nil {
			cfg.MCP.Enabled = b
		}
	}
	if envMCPAddr := strings.TrimSpace(os.Getenv(EnvMCPAddr)); envMCPAddr != "" {
		cfg.MCP.Addr = envMCPAddr
	}
	if envWebAddr := strings.TrimSpace(os.Getenv(EnvWebAddr)); envWebAddr != "" {
		cfg.Web.Addr = envWebAddr
	}
	if envUser := strings.TrimSpace(os.Getenv(EnvWebUsername)); envUser != "" {
		cfg.Web.Username = envUser
	}
	if envHash := strings.TrimSpace(os.Getenv(EnvWebPasswordHash)); envHash != "" {
		cfg.Web.PasswordHash = envHash
	}
	if envHosts := strings.TrimSpace(os.Getenv(EnvWebAllowedHosts)); envHosts != "" {
		cfg.Web.AllowedHosts = ParseHostList(envHosts)
	}
	if raw := strings.TrimSpace(os.Getenv(EnvWebTrustProxy)); raw != "" {
		if b, err := strconv.ParseBool(raw); err == nil {
			cfg.Web.TrustProxy = b
		}
	}
	return cfg, nil
}

// ParseHostList splits a comma-separated host list into normalized lowercase entries.
func ParseHostList(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, p := range parts {
		h := strings.ToLower(strings.TrimSpace(p))
		if h == "" {
			continue
		}
		if _, ok := seen[h]; ok {
			continue
		}
		seen[h] = struct{}{}
		out = append(out, h)
	}
	return out
}

// ResolveWebPasswordHash returns the active PBKDF2 password hash for the Web UI.
// Precedence: config/ORBIX_WEB_PASSWORD_HASH > ORBIX_WEB_PASSWORD (hashed in memory).
func ResolveWebPasswordHash(cfg Config) (string, error) {
	if h := strings.TrimSpace(cfg.Web.PasswordHash); h != "" {
		if !IsValidPasswordHash(h) {
			return "", errors.New("configured web password_hash has invalid format (expected pbkdf2-sha256)")
		}
		return h, nil
	}
	if plain := os.Getenv(EnvWebPassword); plain != "" {
		return HashPassword(plain)
	}
	return "", nil
}

// LoadToken reads the Admin API token from ORBIX_ADMIN_TOKEN or admin.token file.
func LoadToken(cfg Config) (string, error) {
	if env := strings.TrimSpace(os.Getenv(EnvAdminToken)); env != "" {
		return env, nil
	}
	raw, err := os.ReadFile(cfg.TokenFilePath())
	if err != nil {
		return "", fmt.Errorf("read admin token (%s): %w (run 'orbix init' first)", cfg.TokenFilePath(), err)
	}
	token := strings.TrimSpace(string(raw))
	if token == "" {
		return "", fmt.Errorf("admin token file %s is empty", cfg.TokenFilePath())
	}
	return token, nil
}

func generateToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate random token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
