package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	DefaultAdminAddr      = "127.0.0.1:9090"
	DefaultWebhookAddr    = "127.0.0.1:9091"
	DefaultCaddyAdminAddr = "127.0.0.1:2019"
	DefaultCaddyProxyAddr = "127.0.0.1:20180"
	DefaultLogLevel       = "info"
	EnvDataDir            = "ORBIX_DATA_DIR"
	EnvAdminAddr          = "ORBIX_ADMIN_ADDR"
	EnvAdminToken         = "ORBIX_ADMIN_TOKEN"
)

type Config struct {
	DataDir        string `json:"data_dir"`
	AdminAddr      string `json:"admin_addr"`
	WebhookAddr    string `json:"webhook_addr"`
	CaddyAdminAddr string `json:"caddy_admin_addr"`
	CaddyProxyAddr string `json:"caddy_proxy_addr"`
	LogLevel       string `json:"log_level"`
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
	if envAddr := strings.TrimSpace(os.Getenv(EnvAdminAddr)); envAddr != "" {
		cfg.AdminAddr = envAddr
	}
	return cfg, nil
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
