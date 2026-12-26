package main

import (
	"context"
	"fmt"
	"time"

	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
	"github.com/spf13/cobra"
)

func newProxyCmd(opts *cliOptions) *cobra.Command {
	proxy := &cobra.Command{Use: "proxy", Short: "Inspect the Caddy edge and configure the Linux Nginx bridge"}
	proxy.AddCommand(&cobra.Command{Use: "status", Short: "Inspect Caddy and Nginx status", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		cli, _, err := opts.newClient()
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), 15*time.Second)
		defer cancel()
		status, err := cli.ProxyStatus(ctx)
		if err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeOutputJSON(status)
		}
		fmt.Printf("Caddy: running=%v address=%s routes=%d\nNginx: supported=%v installed=%v enabled=%v tls=%s sites=%d\n", status.CaddyRunning, status.CaddyProxyAddr, status.CaddyRouteCount, status.Nginx.Supported, status.Nginx.BridgeInstalled, status.Nginx.Enabled, status.Nginx.TLSMode, len(status.Nginx.ManagedSites))
		if status.Nginx.LastError != "" {
			fmt.Printf("Nginx error: %s\n", status.Nginx.LastError)
		}
		if status.Nginx.BootstrapHint != "" {
			fmt.Printf("Bootstrap: %s\n", status.Nginx.BootstrapHint)
		}
		return nil
	}})
	nginx := &cobra.Command{Use: "nginx", Short: "Configure the server Nginx bridge"}
	var enable, disable bool
	var req contracts.NginxSetupRequest
	configure := &cobra.Command{Use: "configure", Short: "Save runtime Nginx settings after verifying the Linux bridge", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		if enable && disable {
			return fmt.Errorf("--enable and --disable are mutually exclusive")
		}
		cli, _, err := opts.newClient()
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), 10*time.Minute)
		defer cancel()
		if !enable && !disable {
			status, err := cli.ProxyStatus(ctx)
			if err != nil {
				return err
			}
			req.Enabled = status.Nginx.Enabled
		} else {
			req.Enabled = enable
		}
		status, err := cli.SetupNginx(ctx, req)
		if err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeOutputJSON(status)
		}
		fmt.Printf("Nginx configured: enabled=%v tls=%s installed=%v\n", status.Enabled, status.TLSMode, status.BridgeInstalled)
		if status.LastError != "" {
			fmt.Printf("Nginx error: %s\n", status.LastError)
		}
		return nil
	}}
	configure.Flags().BoolVar(&enable, "enable", false, "Enable the Nginx bridge")
	configure.Flags().BoolVar(&disable, "disable", false, "Disable the bridge (requires no nginx_https domains)")
	configure.Flags().StringVar(&req.TLSMode, "tls", "none", "TLS mode: none, certbot, wildcard")
	configure.Flags().StringVar(&req.CertbotEmail, "certbot-email", "", "Email for Let's Encrypt registration")
	configure.Flags().StringVar(&req.WildcardCertPath, "wildcard-cert", "", "Absolute certificate path within installer allowed_cert_dirs")
	configure.Flags().StringVar(&req.WildcardKeyPath, "wildcard-key", "", "Absolute private key path within installer allowed_cert_dirs")
	nginx.AddCommand(configure)
	proxy.AddCommand(nginx)
	return proxy
}
