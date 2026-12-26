package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

func attachPhase3Commands(root *cobra.Command, opts *cliOptions) {
	root.AddCommand(
		newDomainsCmd(opts),
		newTunnelCmd(opts),
		newDNSCmd(opts),
		newProxyCmd(opts),
	)
}

func newDomainsCmd(opts *cliOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "domains",
		Short: "Manage custom domains, Caddy routes, Cloudflare Tunnel, and GoDaddy/Direct HTTPS",
	}

	var (
		localOnly  bool
		exposeMode string
	)
	addCmd := &cobra.Command{
		Use:   "add <app> <hostname>",
		Short: "Attach a custom domain or subdomain to an application",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()

			mode := strings.TrimSpace(exposeMode)
			if mode == "" && localOnly {
				mode = "local_only"
			}

			d, err := cli.AddDomain(ctx, contracts.AddDomainRequest{
				App:        args[0],
				Hostname:   args[1],
				ExposeMode: mode,
				LocalOnly:  localOnly,
			})
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(d)
			}
			fmt.Printf("Attached domain %q to %q (mode=%s, provider=%s, status=%s, tls=%v)\n",
				d.Hostname, args[0], d.ExposeMode, d.DNSProvider, d.TunnelRouteStatus, d.TLSVerified)
			if d.ExposeMode == "cloudflare_tunnel" && d.CloudflareRecordID != "" {
				fmt.Printf("  Cloudflare DNS Record: %s (zone %s)\n", d.CloudflareRecordID, d.CloudflareZoneID)
			}
			if d.ExposeMode == "direct_https" {
				if d.DNSProvider == "godaddy" {
					fmt.Printf("  GoDaddy DNS A Record:  %s.%s -> %s (managed by Orbix)\n", d.CloudflareRecordID, d.CloudflareZoneID, d.PublicIP)
					fmt.Printf("  HTTPS:                 Caddy Automatic TLS (Let's Encrypt) on ports 80/443\n")
				} else {
					ipHint := d.PublicIP
					if ipHint == "" {
						ipHint = "<YOUR_PUBLIC_IP>"
					}
					fmt.Printf("  Next step (DNS):       Create an A record for %q pointing to %s in GoDaddy (or your DNS provider).\n", d.Hostname, ipHint)
					fmt.Printf("  Firewall / Router:     Forward TCP ports 80 and 443 to this server for Caddy Let's Encrypt HTTPS.\n")
				}
			}
			return nil
		},
	}
	addCmd.Flags().StringVar(&exposeMode, "mode", "", "Exposure mode: cloudflare_tunnel (default), direct_https (Caddy TLS), nginx_https (server Nginx bridge), or local_only")
	addCmd.Flags().BoolVar(&localOnly, "local-only", false, "Shortcut for --mode local_only (local Caddy reverse proxy only)")

	var appFilter string
	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List configured domains",
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			res, err := cli.ListDomains(ctx, appFilter)
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(res)
			}
			if res.Total == 0 {
				fmt.Println("No domains configured yet. Attach one with 'orbix domains add <app> <hostname> [--mode direct_https|cloudflare_tunnel|local_only]'.")
				return nil
			}
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "HOSTNAME\tAPP ID\tMODE\tPROVIDER\tSTATUS\tPUBLIC IP / RECORD")
			for _, d := range res.Items {
				mode := d.ExposeMode
				if mode == "" {
					mode = "cloudflare_tunnel"
				}
				prov := d.DNSProvider
				if prov == "" {
					prov = "-"
				}
				target := d.PublicIP
				if target == "" {
					target = d.CloudflareRecordID
				}
				if target == "" {
					target = "-"
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", d.Hostname, d.AppID[:8], mode, prov, d.TunnelRouteStatus, target)
			}
			return w.Flush()
		},
	}
	listCmd.Flags().StringVar(&appFilter, "app", "", "Filter domains by application name or ID")

	var forceYes bool
	removeCmd := &cobra.Command{
		Use:   "remove <hostname>",
		Short: "Remove a domain route and delete its Orbix-managed DNS record (Cloudflare or GoDaddy)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			hostname := args[0]
			if !forceYes {
				if opts.nonInteractive {
					return errors.New("destructive action requires --yes in non-interactive mode")
				}
				fmt.Printf("Remove domain %q and any Orbix-managed DNS record? Type 'yes' to confirm: ", hostname)
				reader := bufio.NewReader(os.Stdin)
				line, _ := reader.ReadString('\n')
				if strings.TrimSpace(strings.ToLower(line)) != "yes" {
					return errors.New("aborted")
				}
			}

			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			if err := cli.RemoveDomain(ctx, hostname); err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(map[string]any{"removed": hostname})
			}
			fmt.Printf("Removed domain %q\n", hostname)
			return nil
		},
	}
	removeCmd.Flags().BoolVarP(&forceYes, "yes", "y", false, "Confirm removal without prompting")

	cmd.AddCommand(addCmd, listCmd, removeCmd)
	return cmd
}

func newTunnelCmd(opts *cliOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tunnel",
		Short: "Configure and inspect Cloudflare Tunnel and Caddy reverse proxy",
	}

	var (
		accountID  string
		apiToken   string
		tunnelName string
		tunnelID   string
	)
	setupCmd := &cobra.Command{
		Use:   "setup",
		Short: "Connect Orbix Deploy to a remotely-managed Cloudflare Tunnel",
		RunE: func(cmd *cobra.Command, args []string) error {
			if apiToken == "" {
				apiToken = strings.TrimSpace(os.Getenv("CLOUDFLARE_API_TOKEN"))
			}
			if accountID == "" {
				accountID = strings.TrimSpace(os.Getenv("CLOUDFLARE_ACCOUNT_ID"))
			}
			if accountID == "" || apiToken == "" {
				return errors.New("provide --account-id and --api-token (or set CLOUDFLARE_ACCOUNT_ID / CLOUDFLARE_API_TOKEN)")
			}

			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()

			st, err := cli.SetupTunnel(ctx, contracts.TunnelSetupRequest{
				AccountID:  accountID,
				APIToken:   apiToken,
				TunnelName: tunnelName,
				TunnelID:   tunnelID,
			})
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(st)
			}
			fmt.Printf("Cloudflare Tunnel configured successfully!\n")
			printTunnelStatus(st)
			return nil
		},
	}
	setupCmd.Flags().StringVar(&accountID, "account-id", "", "Cloudflare Account ID (or env CLOUDFLARE_ACCOUNT_ID)")
	setupCmd.Flags().StringVar(&apiToken, "api-token", "", "Scoped Cloudflare API Token (or env CLOUDFLARE_API_TOKEN)")
	setupCmd.Flags().StringVar(&tunnelName, "name", "orbix-deploy", "Name for newly created tunnel")
	setupCmd.Flags().StringVar(&tunnelID, "tunnel-id", "", "Optional existing remotely-managed Cloudflare Tunnel ID to attach")

	statusCmd := &cobra.Command{
		Use:   "status",
		Short: "Check Cloudflare Tunnel and Caddy reverse proxy status",
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			st, err := cli.TunnelStatus(ctx)
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(st)
			}
			printTunnelStatus(st)
			return nil
		},
	}

	cmd.AddCommand(setupCmd, statusCmd)
	return cmd
}

func printTunnelStatus(st contracts.TunnelStatusDTO) {
	fmt.Printf("  Tunnel Configured: %v\n", st.Configured)
	if st.Configured {
		fmt.Printf("  Tunnel Name / ID:  %s (%s)\n", st.TunnelName, st.TunnelID)
		fmt.Printf("  Remote CF Status:  %s (connections=%d)\n", st.RemoteStatus, st.Connections)
		fmt.Printf("  cloudflared:       running=%v (pid=%d)\n", st.CloudflaredRunning, st.CloudflaredPID)
	}
	fmt.Printf("  Caddy Proxy:       running=%v (addr=%s, routes=%d)\n", st.CaddyRunning, st.CaddyProxyAddr, st.CaddyRouteCount)
}

func newDNSCmd(opts *cliOptions) *cobra.Command {
	dnsCmd := &cobra.Command{
		Use:   "dns",
		Short: "Configure external DNS providers (GoDaddy) and Direct HTTPS public IP",
	}

	gdCmd := &cobra.Command{
		Use:   "godaddy",
		Short: "Configure GoDaddy DNS API and/or public IPv4 for Direct HTTPS (:80/:443 Let's Encrypt)",
	}

	var (
		apiKey    string
		apiSecret string
		publicIP  string
	)
	setupCmd := &cobra.Command{
		Use:   "setup",
		Short: "Store GoDaddy API credentials (optional) and server public IPv4 for Direct HTTPS",
		RunE: func(cmd *cobra.Command, args []string) error {
			if apiKey == "" {
				apiKey = strings.TrimSpace(os.Getenv("GODADDY_API_KEY"))
			}
			if apiSecret == "" {
				apiSecret = strings.TrimSpace(os.Getenv("GODADDY_API_SECRET"))
			}
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			st, err := cli.SetupGoDaddy(ctx, contracts.GoDaddySetupRequest{
				APIKey:    apiKey,
				APISecret: apiSecret,
				PublicIP:  publicIP,
			})
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(st)
			}
			fmt.Println("GoDaddy / Direct HTTPS configuration saved!")
			printGoDaddyStatus(st)
			return nil
		},
	}
	setupCmd.Flags().StringVar(&apiKey, "api-key", "", "GoDaddy Production API Key (optional; or env GODADDY_API_KEY)")
	setupCmd.Flags().StringVar(&apiSecret, "api-secret", "", "GoDaddy Production API Secret (optional; or env GODADDY_API_SECRET)")
	setupCmd.Flags().StringVar(&publicIP, "public-ip", "", "Public IPv4 address for A records (auto-detected if omitted)")

	statusCmd := &cobra.Command{
		Use:   "status",
		Short: "Check GoDaddy DNS API status and detected public IPv4",
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			st, err := cli.GoDaddyStatus(ctx)
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(st)
			}
			printGoDaddyStatus(st)
			return nil
		},
	}

	gdCmd.AddCommand(setupCmd, statusCmd)
	dnsCmd.AddCommand(gdCmd)
	return dnsCmd
}

func printGoDaddyStatus(st contracts.GoDaddyStatusDTO) {
	fmt.Printf("  GoDaddy API Configured: %v\n", st.APIConfigured)
	if st.PublicIP != "" {
		fmt.Printf("  Configured Public IP:   %s\n", st.PublicIP)
	}
	if st.DetectedIP != "" {
		fmt.Printf("  Detected Public IP:     %s\n", st.DetectedIP)
	}
	if !st.APIConfigured {
		fmt.Println("  Note: Without GoDaddy API keys, 'direct_https' domains still work with automatic Caddy Let's Encrypt HTTPS;")
		fmt.Println("        just point an A record in GoDaddy DNS to the Public IP above and forward ports 80/443.")
	}
}
