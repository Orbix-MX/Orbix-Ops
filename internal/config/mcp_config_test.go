package config

import "testing"

func TestMCPDefaultsAreOffAndLoopback(t *testing.T) {
	cfg, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MCP.Enabled || cfg.MCP.Addr != DefaultMCPAddr {
		t.Fatalf("unexpected MCP defaults: %+v", cfg.MCP)
	}
}

func TestMCPEnvOverrides(t *testing.T) {
	t.Setenv(EnvMCPEnabled, "true")
	t.Setenv(EnvMCPAddr, "127.0.0.1:9500")
	cfg, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.MCP.Enabled || cfg.MCP.Addr != "127.0.0.1:9500" {
		t.Fatalf("env overrides ignored: %+v", cfg.MCP)
	}
}

func TestMCPConfigValidateFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  MCPConfig
		ok   bool
	}{
		{"loopback", MCPConfig{Addr: "127.0.0.1:9093"}, true},
		{"ipv6 loopback", MCPConfig{Addr: "[::1]:9093"}, true},
		{"localhost", MCPConfig{Addr: "localhost:9093"}, true},
		{"all interfaces", MCPConfig{Addr: "0.0.0.0:9093"}, false},
		{"empty host", MCPConfig{Addr: ":9093"}, false},
		{"public with hosts", MCPConfig{Addr: "0.0.0.0:9093", AllowedHosts: []string{"mcp.example.com"}}, true},
		{"missing port", MCPConfig{Addr: "127.0.0.1"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.cfg.Validate(); (err == nil) != tc.ok {
				t.Fatalf("Validate() error = %v, want ok=%v", err, tc.ok)
			}
		})
	}
}
