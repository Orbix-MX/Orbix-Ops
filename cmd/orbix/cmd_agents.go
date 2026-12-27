package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/orbix-deploy/orbix-deploy/internal/config"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

func attachAgentCommands(root, apps *cobra.Command, opts *cliOptions) {
	logs := &cobra.Command{Use: "agent-logs", Short: "Control agent access to application logs"}
	for _, enabled := range []bool{true, false} {
		verb := "disable"
		if enabled {
			verb = "enable"
		}
		logs.AddCommand(&cobra.Command{Use: verb + " <app>", Short: verb + " agent log access", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
			c, _, err := opts.newClient()
			if err != nil {
				return err
			}
			app, err := c.SetAgentLogAccess(cmd.Context(), args[0], enabled)
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(app)
			}
			fmt.Printf("%s: agent log access %t\n", app.Name, app.AgentLogAccess)
			return nil
		}})
	}
	logs.AddCommand(&cobra.Command{Use: "status [app]", Short: "Show agent log access", Args: cobra.MaximumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		c, _, err := opts.newClient()
		if err != nil {
			return err
		}
		if len(args) == 1 {
			app, err := c.GetApp(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(app)
			}
			fmt.Printf("%s: agent log access %t\n", app.Name, app.AgentLogAccess)
			return nil
		}
		out, err := c.ListApps(cmd.Context())
		if err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeOutputJSON(out)
		}
		for _, a := range out.Items {
			fmt.Printf("%s: %t\n", a.Name, a.AgentLogAccess)
		}
		return nil
	}})
	apps.AddCommand(logs)
	agents := &cobra.Command{Use: "agents", Short: "Manage agent credentials and connections"}
	tokens := &cobra.Command{Use: "tokens", Short: "Manage agent tokens"}
	var name, appList, expires string
	create := &cobra.Command{Use: "create", Short: "Create an agent token (shown once)", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		days, err := parseAgentExpiry(expires)
		if err != nil {
			return err
		}
		c, _, err := opts.newClient()
		if err != nil {
			return err
		}
		out, err := c.CreateAgentToken(cmd.Context(), contracts.CreateAgentTokenRequest{Name: name, Apps: strings.Split(appList, ","), ExpiresInDays: days})
		if err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeOutputJSON(out)
		}
		fmt.Printf("Token %s (%s), expires %s. Save it now; it will not be shown again.\n%s\n", out.Token.ID, out.Token.Name, out.Token.ExpiresAt.Format("2006-01-02"), out.Plaintext)
		return nil
	}}
	create.Flags().StringVar(&name, "name", "", "Unique token name")
	create.Flags().StringVar(&appList, "apps", "", "Comma-separated application names or IDs, or *")
	create.Flags().StringVar(&expires, "expires", "90d", "Lifetime in days (1d-365d)")
	_ = create.MarkFlagRequired("name")
	_ = create.MarkFlagRequired("apps")
	tokens.AddCommand(create, &cobra.Command{Use: "list", Short: "List tokens without secrets", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		c, _, err := opts.newClient()
		if err != nil {
			return err
		}
		out, err := c.ListAgentTokens(cmd.Context())
		if err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeOutputJSON(out)
		}
		for _, t := range out.Items {
			fmt.Printf("%s  %s  %s  expires %s\n", t.ID, t.Name, t.Status, t.ExpiresAt.Format("2006-01-02"))
		}
		return nil
	}}, &cobra.Command{Use: "revoke <id>", Short: "Revoke a token and stop its open calls", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		c, _, err := opts.newClient()
		if err != nil {
			return err
		}
		if err := c.RevokeAgentToken(cmd.Context(), args[0]); err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeOutputJSON(map[string]any{"revoked": true, "id": args[0]})
		}
		fmt.Println("Agent token revoked.")
		return nil
	}})
	sessions := &cobra.Command{Use: "sessions", Short: "Inspect agent activity"}
	sessions.AddCommand(&cobra.Command{Use: "list", Short: "List connected agents and recent activity", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		c, _, err := opts.newClient()
		if err != nil {
			return err
		}
		out, err := c.ListAgentSessions(cmd.Context())
		if err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeOutputJSON(out)
		}
		fmt.Printf("MCP enabled: %t; connected: %d\n", out.MCPEnabled, out.ConnectedCount)
		for _, s := range out.Items {
			fmt.Printf("%s  %s  %s  open follows: %d\n", s.ID, s.TokenName, s.ClientName, s.OpenFollows)
		}
		for _, a := range out.Activity {
			fmt.Printf("24h: %s  calls: %d  entries: %d\n", a.TokenName, a.Calls, a.Entries)
		}
		return nil
	}}, &cobra.Command{Use: "disconnect <id>", Short: "Disconnect open calls; revoke the token to prevent new calls", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		c, _, err := opts.newClient()
		if err != nil {
			return err
		}
		if err := c.DisconnectAgentSession(cmd.Context(), args[0]); err != nil {
			return err
		}
		warning := "Disconnecting does not prevent the agent from calling again; revoke its token to prevent new calls."
		if opts.jsonOutput {
			return writeOutputJSON(map[string]any{"disconnected": true, "id": args[0], "warning": warning})
		}
		fmt.Println(warning)
		return nil
	}})
	agents.AddCommand(tokens, sessions)
	root.AddCommand(agents, newMCPCommand(opts))
}
func parseAgentExpiry(raw string) (int, error) {
	if !strings.HasSuffix(raw, "d") {
		return 0, errors.New("expires must be a number of days, e.g. 90d")
	}
	days, err := strconv.Atoi(strings.TrimSuffix(raw, "d"))
	if err != nil || days < 1 || days > 365 {
		return 0, errors.New("expires must be between 1d and 365d")
	}
	return days, nil
}
func newMCPCommand(opts *cliOptions) *cobra.Command {
	mcp := &cobra.Command{Use: "mcp", Short: "Configure the read-only MCP listener"}
	mcp.AddCommand(&cobra.Command{Use: "status", Short: "Show saved MCP configuration", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(opts.dataDir)
		if err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeOutputJSON(cfg.MCP)
		}
		fmt.Printf("MCP enabled: %t\nAddress: %s\nAllowed hosts: %s\n", cfg.MCP.Enabled, cfg.MCP.Addr, strings.Join(cfg.MCP.AllowedHosts, ", "))
		return nil
	}})
	var enable, disable bool
	var addr, hosts string
	configure := &cobra.Command{Use: "configure", Short: "Save MCP configuration (requires orbixd restart)", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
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
			cfg.MCP.Enabled = true
		}
		if disable {
			cfg.MCP.Enabled = false
		}
		if cmd.Flags().Changed("addr") {
			cfg.MCP.Addr = strings.TrimSpace(addr)
		}
		if cmd.Flags().Changed("allowed-hosts") {
			cfg.MCP.AllowedHosts = config.ParseHostList(hosts)
		}
		if err := cfg.MCP.Validate(); err != nil {
			return err
		}
		if err := config.Save(cfg); err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeOutputJSON(map[string]any{"mcp": cfg.MCP, "restart_required": true})
		}
		fmt.Println("MCP configuration saved. Restart orbixd for changes to take effect.")
		return nil
	}}
	configure.Flags().BoolVar(&enable, "enable", false, "Enable MCP listener")
	configure.Flags().BoolVar(&disable, "disable", false, "Disable MCP listener")
	configure.Flags().StringVar(&addr, "addr", "", "MCP listen address")
	configure.Flags().StringVar(&hosts, "allowed-hosts", "", "Comma-separated Host allowlist")
	mcp.AddCommand(configure)
	return mcp
}
