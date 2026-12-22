package main

import (
	"context"
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

func attachPhase4Commands(root *cobra.Command, appsCmd *cobra.Command, deploymentsCmd *cobra.Command, opts *cliOptions) {
	appsCmd.AddCommand(
		newAppsSetGitTokenCmd(opts),
		newAppsRemoveGitTokenCmd(opts),
	)
	deploymentsCmd.AddCommand(
		newDeploymentsRollbackCmd(opts),
		newDeploymentsCancelCmd(opts),
	)
	root.AddCommand(newWebhookCmd(opts), newRuntimesCmd(opts), newBackupCmd(opts))
}

func newAppsSetGitTokenCmd(opts *cliOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "set-git-token <app> <pat>",
		Short: "Store an encrypted Git Personal Access Token (Azure DevOps, GitHub, GitLab) for private repos",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			res, err := cli.SetAppGitToken(ctx, args[0], args[1])
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(res)
			}
			fmt.Printf("Stored encrypted Git PAT for %q\n", args[0])
			return nil
		},
	}
}

func newAppsRemoveGitTokenCmd(opts *cliOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "remove-git-token <app>",
		Short: "Remove the stored Git PAT for an application",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := cli.DeleteAppGitToken(ctx, args[0]); err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(map[string]any{"app": args[0], "removed": true})
			}
			fmt.Printf("Removed Git PAT for %q\n", args[0])
			return nil
		},
	}
}

func newDeploymentsRollbackCmd(opts *cliOptions) *cobra.Command {
	var targetID string
	cmd := &cobra.Command{
		Use:   "rollback <app>",
		Short: "Roll back an application to its previous retained healthy release",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()

			dep, err := cli.Rollback(ctx, args[0], targetID)
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(dep)
			}
			fmt.Printf("Rollback deployment #%d succeeded for %q\n", dep.SequenceNum, args[0])
			fmt.Printf("  ID:     %s\n", dep.ID)
			fmt.Printf("  Commit: %s (%s)\n", shortCommit(dep.CommitSHA), dep.CommitMessage)
			fmt.Printf("  Port:   127.0.0.1:%d\n", dep.AssignedPort)
			return nil
		},
	}
	cmd.Flags().StringVar(&targetID, "deployment", "", "Optional specific deployment ID to roll back to")
	return cmd
}

func newDeploymentsCancelCmd(opts *cliOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "cancel <deployment-id>",
		Short: "Cancel an in-flight deployment",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			dep, err := cli.CancelDeployment(ctx, args[0])
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(dep)
			}
			fmt.Printf("Cancelled deployment %s (status=%s)\n", dep.ID, dep.Status)
			return nil
		},
	}
}

func newWebhookCmd(opts *cliOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "webhook",
		Short: "Configure and inspect GitHub continuous deployment webhooks",
	}

	var (
		secret     string
		autoDeploy bool
		hostname   string
	)
	configureCmd := &cobra.Command{
		Use:   "configure <app>",
		Short: "Generate/set HMAC secret and enable automatic GitHub push deployments",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			res, err := cli.ConfigureWebhook(ctx, args[0], contracts.ConfigureWebhookRequest{
				Secret:          secret,
				AutoDeploy:      autoDeploy,
				WebhookHostname: hostname,
			})
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(res)
			}
			fmt.Printf("Configured CI/CD Webhook for %q\n", res.AppName)
			fmt.Printf("  GitHub Path: %s\n", res.EndpointPath)
			fmt.Printf("  Azure Path:  %s\n", res.AzureEndpointPath)
			if res.WebhookHostname != "" {
				fmt.Printf("  GitHub URL:  https://%s%s\n", res.WebhookHostname, res.EndpointPath)
				fmt.Printf("  Azure URL:   https://%s%s\n", res.WebhookHostname, res.AzureEndpointPath)
			}
			fmt.Printf("  Auto Deploy: %v\n", res.AutoDeploy)
			fmt.Printf("  Secret:      %s (save in GitHub HMAC Secret OR Azure Service Hooks Basic Password / X-Orbix-Webhook-Token; shown once)\n", res.WebhookSecret)
			return nil
		},
	}
	configureCmd.Flags().StringVar(&secret, "secret", "", "Custom webhook HMAC secret (auto-generated if omitted)")
	configureCmd.Flags().BoolVar(&autoDeploy, "auto-deploy", true, "Enable automatic deployments on matching branch push")
	configureCmd.Flags().StringVar(&hostname, "hostname", "", "Optional public hostname to expose /webhooks/* via Caddy")

	statusCmd := &cobra.Command{
		Use:   "status <app>",
		Short: "Show webhook configuration and recent GitHub deliveries",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			st, err := cli.WebhookStatus(ctx, args[0])
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(st)
			}
			fmt.Printf("Webhook Status for %q\n", st.AppName)
			fmt.Printf("  Configured:  %v\n", st.Configured)
			fmt.Printf("  Auto Deploy: %v\n", st.AutoDeploy)
			fmt.Printf("  GitHub Path: %s\n", st.EndpointPath)
			fmt.Printf("  Azure Path:  %s\n", st.AzureEndpointPath)
			if len(st.RecentEvents) > 0 {
				fmt.Println("\nRecent Deliveries:")
				w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
				fmt.Fprintln(w, "TIME\tEVENT\tBRANCH\tSTATUS\tSIG OK\tREASON")
				for _, ev := range st.RecentEvents {
					fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%v\t%s\n",
						ev.ReceivedAt.Format(time.RFC3339), ev.EventType, ev.Branch, ev.Status, ev.SignatureValid, ev.Reason)
				}
				_ = w.Flush()
			}
			return nil
		},
	}

	cmd.AddCommand(configureCmd, statusCmd)
	return cmd
}

func newRuntimesCmd(opts *cliOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "runtimes",
		Short: "Inspect available native application runtimes on the daemon host",
	}

	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List registered runtimes and host readiness",
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			res, err := cli.ListRuntimes(ctx)
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(res)
			}
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "RUNTIME\tAVAILABLE\tDETAIL")
			for _, it := range res.Items {
				fmt.Fprintf(w, "%s\t%v\t%s\n", it.Type, it.Available, it.Detail)
			}
			return w.Flush()
		},
	}

	inspectCmd := &cobra.Command{
		Use:   "inspect <runtime>",
		Short: "Inspect a specific runtime (python, go, node)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			info, err := cli.InspectRuntime(ctx, args[0])
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(info)
			}
			fmt.Printf("Runtime: %s\n  Available: %v\n  Detail:    %s\n", info.Type, info.Available, info.Detail)
			return nil
		},
	}

	cmd.AddCommand(listCmd, inspectCmd)
	return cmd
}

func newBackupCmd(opts *cliOptions) *cobra.Command {
	var outputPath string
	cmd := &cobra.Command{
		Use:   "backup",
		Short: "Create a consistent online snapshot of the Orbix SQLite database",
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			res, err := cli.Backup(ctx, outputPath)
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(res)
			}
			fmt.Printf("Created SQLite backup at %s (%d bytes)\n", res.Path, res.SizeBytes)
			return nil
		},
	}
	cmd.Flags().StringVarP(&outputPath, "output", "o", "", "Destination file path (defaults to <data-dir>/backups/orbix-<timestamp>.db)")
	return cmd
}
