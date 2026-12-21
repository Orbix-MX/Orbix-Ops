package main

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/orbix-deploy/orbix-deploy/internal/config"
)

func attachWebCommands(root *cobra.Command, opts *cliOptions) {
	webCmd := &cobra.Command{
		Use:   "web",
		Short: "Configure and manage the built-in orbixd Web UI for VPS access",
	}

	webCmd.AddCommand(
		newWebStatusCmd(opts),
		newWebConfigureCmd(opts),
		newWebSetPasswordCmd(opts),
		newWebToggleCmd(opts, true),
		newWebToggleCmd(opts, false),
	)
	root.AddCommand(webCmd)
}

func newWebStatusCmd(opts *cliOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show Web UI configuration status (without exposing credentials)",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(opts.dataDir)
			if err != nil {
				return err
			}
			hash, hashErr := config.ResolveWebPasswordHash(cfg)
			pwdConfigured := hashErr == nil && hash != ""
			out := map[string]any{
				"enabled":             cfg.Web.Enabled,
				"addr":                cfg.Web.Addr,
				"username":            cfg.Web.Username,
				"password_configured": pwdConfigured,
				"allowed_hosts":       cfg.Web.AllowedHosts,
				"trust_proxy":         cfg.Web.TrustProxy,
				"session_ttl_hours":   cfg.Web.SessionTTLHours,
				"config_path":         cfg.ConfigFilePath(),
			}
			if opts.jsonOutput {
				return writeOutputJSON(out)
			}
			fmt.Printf("Orbix Web UI Configuration\n")
			fmt.Printf("  Enabled:           %v\n", cfg.Web.Enabled)
			fmt.Printf("  Listen Addr:       %s\n", cfg.Web.Addr)
			fmt.Printf("  Username:          %s\n", cfg.Web.Username)
			fmt.Printf("  Password set:      %v\n", pwdConfigured)
			if len(cfg.Web.AllowedHosts) > 0 {
				fmt.Printf("  Allowed Hosts:     %s\n", strings.Join(cfg.Web.AllowedHosts, ", "))
			} else {
				fmt.Printf("  Allowed Hosts:     (any valid host)\n")
			}
			fmt.Printf("  Trust Proxy:       %v\n", cfg.Web.TrustProxy)
			fmt.Printf("  Session TTL:       %dh\n", cfg.Web.SessionTTLHours)
			fmt.Printf("  Config File:       %s\n", cfg.ConfigFilePath())
			if cfg.Web.Enabled && !pwdConfigured {
				fmt.Printf("\nWarning: Web UI is enabled but no password is set. Run 'orbix web set-password' before starting orbixd.\n")
			}
			return nil
		},
	}
}

func newWebConfigureCmd(opts *cliOptions) *cobra.Command {
	var (
		enable            bool
		disable           bool
		addr              string
		username          string
		allowedHosts      string
		clearAllowedHosts bool
		trustProxy        bool
		sessionTTLHours   int
	)
	cmd := &cobra.Command{
		Use:   "configure",
		Short: "Configure Web UI listener address, username, allowed hosts, proxy trust, and session TTL",
		RunE: func(cmd *cobra.Command, args []string) error {
			if enable && disable {
				return errors.New("cannot specify both --enable and --disable")
			}
			if _, err := config.Init(opts.dataDir, opts.adminAddr); err != nil {
				return err
			}
			cfg, err := config.Load(opts.dataDir)
			if err != nil {
				return err
			}
			if enable {
				cfg.Web.Enabled = true
			}
			if disable {
				cfg.Web.Enabled = false
			}
			if cmd.Flags().Changed("addr") {
				addr = strings.TrimSpace(addr)
				if _, _, err := net.SplitHostPort(addr); err != nil {
					return fmt.Errorf("invalid --addr %q (expected host:port, e.g. 127.0.0.1:9092): %w", addr, err)
				}
				cfg.Web.Addr = addr
			}
			if cmd.Flags().Changed("username") {
				u := strings.TrimSpace(username)
				if u == "" {
					return errors.New("username cannot be empty")
				}
				cfg.Web.Username = u
			}
			if clearAllowedHosts {
				cfg.Web.AllowedHosts = nil
			} else if cmd.Flags().Changed("allowed-hosts") {
				cfg.Web.AllowedHosts = config.ParseHostList(allowedHosts)
			}
			if cmd.Flags().Changed("trust-proxy") {
				cfg.Web.TrustProxy = trustProxy
			}
			if cmd.Flags().Changed("session-ttl-hours") {
				if sessionTTLHours < 1 || sessionTTLHours > 168 {
					return errors.New("session-ttl-hours must be between 1 and 168")
				}
				cfg.Web.SessionTTLHours = sessionTTLHours
			}
			if err := config.Save(cfg); err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(map[string]any{
					"enabled":             cfg.Web.Enabled,
					"addr":                cfg.Web.Addr,
					"username":            cfg.Web.Username,
					"password_configured": cfg.Web.PasswordHash != "",
					"allowed_hosts":       cfg.Web.AllowedHosts,
					"trust_proxy":         cfg.Web.TrustProxy,
					"session_ttl_hours":   cfg.Web.SessionTTLHours,
					"config_path":         cfg.ConfigFilePath(),
				})
			}
			fmt.Printf("Updated Web UI configuration in %s\n", cfg.ConfigFilePath())
			fmt.Printf("  Enabled:       %v\n", cfg.Web.Enabled)
			fmt.Printf("  Listen Addr:   %s\n", cfg.Web.Addr)
			fmt.Printf("  Username:      %s\n", cfg.Web.Username)
			if len(cfg.Web.AllowedHosts) > 0 {
				fmt.Printf("  Allowed Hosts: %s\n", strings.Join(cfg.Web.AllowedHosts, ", "))
			}
			fmt.Printf("\nRestart orbixd for changes to take effect.\n")
			return nil
		},
	}

	f := cmd.Flags()
	f.BoolVar(&enable, "enable", false, "Enable the built-in Web UI listener")
	f.BoolVar(&disable, "disable", false, "Disable the built-in Web UI listener")
	f.StringVar(&addr, "addr", "", "Web UI listen address (e.g. 127.0.0.1:9092 or 0.0.0.0:9092)")
	f.StringVar(&username, "username", "", "Web UI login username (default: admin)")
	f.StringVar(&allowedHosts, "allowed-hosts", "", "Comma-separated Host allowlist (e.g. panel.example.com,localhost)")
	f.BoolVar(&clearAllowedHosts, "clear-allowed-hosts", false, "Clear Host allowlist")
	f.BoolVar(&trustProxy, "trust-proxy", true, "Trust X-Forwarded-Proto and X-Forwarded-For from reverse proxy")
	f.IntVar(&sessionTTLHours, "session-ttl-hours", 12, "Session cookie lifetime in hours (1-168)")
	return cmd
}

func newWebSetPasswordCmd(opts *cliOptions) *cobra.Command {
	var (
		username      string
		passwordStdin bool
		enable        bool
	)
	cmd := &cobra.Command{
		Use:   "set-password",
		Short: "Set or rotate the Web UI login password (stored as PBKDF2-HMAC-SHA256 hash)",
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := config.Init(opts.dataDir, opts.adminAddr); err != nil {
				return err
			}
			cfg, err := config.Load(opts.dataDir)
			if err != nil {
				return err
			}

			var password string
			if passwordStdin {
				reader := bufio.NewReader(os.Stdin)
				line, rerr := reader.ReadString('\n')
				if rerr != nil && len(line) == 0 {
					return fmt.Errorf("read password from stdin: %w", rerr)
				}
				password = strings.TrimRight(line, "\r\n")
			} else {
				if opts.nonInteractive {
					return errors.New("cannot prompt in --non-interactive mode; pass --password-stdin")
				}
				p1, err := readPasswordPrompt("New Web UI password (min 10 chars): ")
				if err != nil {
					return err
				}
				p2, err := readPasswordPrompt("Confirm Web UI password: ")
				if err != nil {
					return err
				}
				if p1 != p2 {
					return errors.New("passwords do not match")
				}
				password = p1
			}

			hash, err := config.HashPassword(password)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("username") {
				u := strings.TrimSpace(username)
				if u == "" {
					return errors.New("username cannot be empty")
				}
				cfg.Web.Username = u
			}
			cfg.Web.PasswordHash = hash
			if enable {
				cfg.Web.Enabled = true
			}
			if err := config.Save(cfg); err != nil {
				return err
			}

			if opts.jsonOutput {
				return writeOutputJSON(map[string]any{
					"username":            cfg.Web.Username,
					"password_configured": true,
					"enabled":             cfg.Web.Enabled,
					"addr":                cfg.Web.Addr,
					"config_path":         cfg.ConfigFilePath(),
				})
			}
			fmt.Printf("Saved Web UI credentials for user %q in %s\n", cfg.Web.Username, cfg.ConfigFilePath())
			if !cfg.Web.Enabled {
				fmt.Printf("Tip: enable the Web UI with 'orbix web enable' and restart orbixd.\n")
			} else {
				fmt.Printf("Restart orbixd for the new credentials to take effect.\n")
			}
			return nil
		},
	}

	f := cmd.Flags()
	f.StringVar(&username, "username", "", "Web UI username (optional, keeps current or 'admin')")
	f.BoolVar(&passwordStdin, "password-stdin", false, "Read password from stdin (recommended for scripts)")
	f.BoolVar(&enable, "enable", false, "Also enable the Web UI listener")
	return cmd
}

func newWebToggleCmd(opts *cliOptions, enable bool) *cobra.Command {
	use := "disable"
	short := "Disable the built-in Web UI listener"
	if enable {
		use = "enable"
		short = "Enable the built-in Web UI listener"
	}
	return &cobra.Command{
		Use:   use,
		Short: short,
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := config.Init(opts.dataDir, opts.adminAddr); err != nil {
				return err
			}
			cfg, err := config.Load(opts.dataDir)
			if err != nil {
				return err
			}
			cfg.Web.Enabled = enable
			if err := config.Save(cfg); err != nil {
				return err
			}
			hash, _ := config.ResolveWebPasswordHash(cfg)
			if opts.jsonOutput {
				return writeOutputJSON(map[string]any{
					"enabled":             cfg.Web.Enabled,
					"addr":                cfg.Web.Addr,
					"password_configured": hash != "",
				})
			}
			if enable {
				fmt.Printf("Web UI enabled on %s (config: %s).\n", cfg.Web.Addr, cfg.ConfigFilePath())
				if hash == "" {
					fmt.Printf("Next step: run 'orbix web set-password' before restarting orbixd.\n")
				} else {
					fmt.Printf("Restart orbixd to start serving the Web UI.\n")
				}
			} else {
				fmt.Printf("Web UI disabled (config: %s). Restart orbixd to apply.\n", cfg.ConfigFilePath())
			}
			return nil
		},
	}
}
