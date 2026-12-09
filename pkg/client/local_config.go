package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const DefaultAdminAddr = "127.0.0.1:9090"

type LocalConnectionConfig struct {
	DataDir   string `json:"data_dir"`
	AdminAddr string `json:"admin_addr"`
	TokenPath string `json:"token_path"`
}

// DefaultDataDir resolves the platform default Orbix Deploy data directory.
func DefaultDataDir() (string, error) {
	if env := strings.TrimSpace(os.Getenv("ORBIX_DATA_DIR")); env != "" {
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
	if os.Geteuid() == 0 {
		return "/var/lib/orbix", nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".orbix"), nil
}

// LoadLocalClient resolves the local Orbix Deploy config.json and admin.token
// and returns a configured Client using the shared HTTP transport.
func LoadLocalClient(dataDir, adminAddrOverride, clientName string) (*Client, LocalConnectionConfig, error) {
	if strings.TrimSpace(dataDir) == "" {
		var err error
		dataDir, err = DefaultDataDir()
		if err != nil {
			return nil, LocalConnectionConfig{}, err
		}
	}

	cfg := LocalConnectionConfig{
		DataDir:   dataDir,
		AdminAddr: DefaultAdminAddr,
		TokenPath: filepath.Join(dataDir, "admin.token"),
	}

	cfgPath := filepath.Join(dataDir, "config.json")
	if raw, err := os.ReadFile(cfgPath); err == nil {
		var parsed struct {
			DataDir   string `json:"data_dir"`
			AdminAddr string `json:"admin_addr"`
		}
		if json.Unmarshal(raw, &parsed) == nil {
			if parsed.AdminAddr != "" {
				cfg.AdminAddr = parsed.AdminAddr
			}
		}
	}

	if envAddr := strings.TrimSpace(os.Getenv("ORBIX_ADMIN_ADDR")); envAddr != "" {
		cfg.AdminAddr = envAddr
	}
	if strings.TrimSpace(adminAddrOverride) != "" {
		cfg.AdminAddr = strings.TrimSpace(adminAddrOverride)
	}

	token := strings.TrimSpace(os.Getenv("ORBIX_ADMIN_TOKEN"))
	if token == "" {
		rawTok, err := os.ReadFile(cfg.TokenPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, cfg, fmt.Errorf("admin token not found at %s (run 'orbix init' first)", cfg.TokenPath)
			}
			return nil, cfg, fmt.Errorf("read admin token: %w", err)
		}
		token = strings.TrimSpace(string(rawTok))
	}
	if token == "" {
		return nil, cfg, fmt.Errorf("admin token is empty")
	}

	return New(cfg.AdminAddr, token, WithClientName(clientName)), cfg, nil
}
