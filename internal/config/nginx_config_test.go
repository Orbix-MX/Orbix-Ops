package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadAppliesNginxDefaults(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"nginx":{"reload_mode":"bogus"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := DefaultNginxConfig(dir)
	if cfg.Nginx.SitesDir != want.SitesDir || cfg.Nginx.TriggerFile != want.TriggerFile || cfg.Nginx.StatusFile != want.StatusFile || cfg.Nginx.AcmeWebroot != want.AcmeWebroot {
		t.Fatalf("paths not defaulted: %+v", cfg.Nginx)
	}
	if cfg.Nginx.ReloadMode != NginxReloadSystemdPath {
		t.Fatalf("invalid reload_mode must fall back to %q, got %q", NginxReloadSystemdPath, cfg.Nginx.ReloadMode)
	}
	if len(cfg.Nginx.AllowedCertDirs) == 0 {
		t.Fatal("allowed_cert_dirs must have defaults")
	}
}

func TestLoadKeepsInstallerNginxPaths(t *testing.T) {
	dir := t.TempDir()
	raw := `{"nginx":{"sites_dir":"/srv/orbix/sites","reload_mode":"sudo","allowed_cert_dirs":["/etc/ssl/custom"]}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Nginx.SitesDir != "/srv/orbix/sites" || cfg.Nginx.ReloadMode != NginxReloadSudo {
		t.Fatalf("installer values overwritten: %+v", cfg.Nginx)
	}
	if len(cfg.Nginx.AllowedCertDirs) != 1 || cfg.Nginx.AllowedCertDirs[0] != "/etc/ssl/custom" {
		t.Fatalf("allowed_cert_dirs overwritten: %v", cfg.Nginx.AllowedCertDirs)
	}
}

func TestEffectiveNginxUpstream(t *testing.T) {
	cfg := Default(t.TempDir())
	if got := cfg.EffectiveNginxUpstream(); got != DefaultCaddyProxyAddr {
		t.Fatalf("default upstream = %q, want %q", got, DefaultCaddyProxyAddr)
	}
	cfg.Nginx.UpstreamAddr = "127.0.0.1:30000"
	if got := cfg.EffectiveNginxUpstream(); got != "127.0.0.1:30000" {
		t.Fatalf("override upstream = %q", got)
	}
}
