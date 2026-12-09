package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

func attachPhase2Commands(root *cobra.Command, appsCmd *cobra.Command, opts *cliOptions) *cobra.Command {
	appsCmd.AddCommand(
		newAppsStartCmd(opts),
		newAppsStopCmd(opts),
		newAppsRestartCmd(opts),
	)

	deploymentsCmd := newDeploymentsCmd(opts)
	root.AddCommand(
		newDeployCmd(opts),
		deploymentsCmd,
		newEnvCmd(opts),
		newSecretsCmd(opts),
		newLogsCmd(opts),
		newMetricsCmd(opts),
	)
	return deploymentsCmd
}

func newAppsStartCmd(opts *cliOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "start <app>",
		Short: "Start the active deployed release of an application",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()

			inst, err := cli.StartApp(ctx, args[0])
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(inst)
			}
			fmt.Printf("Started %q (pid=%d, port=%d, status=%s)\n", args[0], inst.PID, inst.Port, inst.Status)
			return nil
		},
	}
}

func newAppsStopCmd(opts *cliOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "stop <app>",
		Short: "Stop a running application cleanly",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			if err := cli.StopApp(ctx, args[0]); err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(map[string]any{"stopped": args[0]})
			}
			fmt.Printf("Stopped %q\n", args[0])
			return nil
		},
	}
}

func newAppsRestartCmd(opts *cliOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "restart <app>",
		Short: "Restart a deployed application",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()

			inst, err := cli.RestartApp(ctx, args[0])
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(inst)
			}
			fmt.Printf("Restarted %q (pid=%d, port=%d, status=%s)\n", args[0], inst.PID, inst.Port, inst.Status)
			return nil
		},
	}
}

func newDeployCmd(opts *cliOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "deploy <app>",
		Short: "Build, validate, and promote a new immutable release for an application",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()

			dep, err := cli.Deploy(ctx, args[0])
			if err != nil {
				if opts.jsonOutput && dep.ID != "" {
					_ = writeOutputJSON(dep)
				}
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(dep)
			}
			fmt.Printf("Deployment #%d succeeded for %q\n", dep.SequenceNum, args[0])
			fmt.Printf("  ID:     %s\n", dep.ID)
			fmt.Printf("  Commit: %s (%s)\n", shortCommit(dep.CommitSHA), dep.CommitMessage)
			fmt.Printf("  Port:   127.0.0.1:%d\n", dep.AssignedPort)
			fmt.Printf("  Status: %s\n", dep.Status)
			return nil
		},
	}
}

func newDeploymentsCmd(opts *cliOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "deployments",
		Short: "Inspect deployment history",
	}

	var limit int
	listCmd := &cobra.Command{
		Use:   "list <app>",
		Short: "List deployments for an application",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			res, err := cli.ListDeployments(ctx, args[0], limit)
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(res)
			}
			if res.Total == 0 {
				fmt.Println("No deployments recorded yet.")
				return nil
			}
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "SEQ\tID\tSTATUS\tTRIGGER\tPORT\tCOMMIT\tCREATED")
			for _, d := range res.Items {
				fmt.Fprintf(w, "#%d\t%s\t%s\t%s\t%d\t%s\t%s\n",
					d.SequenceNum, d.ID[:8], d.Status, d.TriggerType, d.AssignedPort, shortCommit(d.CommitSHA), d.CreatedAt.Format(time.RFC3339))
			}
			return w.Flush()
		},
	}
	listCmd.Flags().IntVar(&limit, "limit", 20, "Maximum deployments to list")

	inspectCmd := &cobra.Command{
		Use:   "inspect <deployment-id>",
		Short: "Inspect a specific deployment record",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			d, err := cli.GetDeployment(ctx, args[0])
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(d)
			}
			fmt.Printf("Deployment #%d (%s)\n", d.SequenceNum, d.ID)
			fmt.Printf("  App ID:      %s\n", d.AppID)
			fmt.Printf("  Status:      %s\n", d.Status)
			fmt.Printf("  Trigger:     %s\n", d.TriggerType)
			fmt.Printf("  Commit:      %s (%s)\n", d.CommitSHA, d.CommitMessage)
			fmt.Printf("  Port:        %d\n", d.AssignedPort)
			fmt.Printf("  Release Dir: %s\n", d.ReleaseDir)
			if d.ErrorMessage != "" {
				fmt.Printf("  Error:       %s\n", d.ErrorMessage)
			}
			return nil
		},
	}

	cmd.AddCommand(listCmd, inspectCmd)
	return cmd
}

func newEnvCmd(opts *cliOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "env",
		Short: "Manage non-secret application environment variables",
	}

	setCmd := &cobra.Command{
		Use:   "set <app> KEY=VALUE",
		Short: "Set an environment variable for an application",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSetEnvOrSecret(opts, args[0], args[1], false)
		},
	}

	listCmd := &cobra.Command{
		Use:   "list <app>",
		Short: "List environment variables and masked secret keys",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			res, err := cli.ListEnv(ctx, args[0])
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(res)
			}
			if res.Total == 0 {
				fmt.Println("No environment variables configured.")
				return nil
			}
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "KEY\tTYPE\tVALUE")
			for _, it := range res.Items {
				kind := "env"
				val := it.Value
				if it.IsSecret {
					kind = "secret"
					val = "********"
				}
				fmt.Fprintf(w, "%s\t%s\t%s\n", it.Key, kind, val)
			}
			return w.Flush()
		},
	}

	removeCmd := &cobra.Command{
		Use:   "remove <app> KEY",
		Short: "Remove an environment variable or secret",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDeleteEnvOrSecret(opts, args[0], args[1])
		},
	}

	cmd.AddCommand(setCmd, listCmd, removeCmd)
	return cmd
}

func newSecretsCmd(opts *cliOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "secrets",
		Short: "Manage encrypted application secrets",
	}

	setCmd := &cobra.Command{
		Use:   "set <app> KEY=VALUE",
		Short: "Encrypt and store a secret for an application",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSetEnvOrSecret(opts, args[0], args[1], true)
		},
	}

	removeCmd := &cobra.Command{
		Use:   "remove <app> KEY",
		Short: "Remove an encrypted secret from an application",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDeleteEnvOrSecret(opts, args[0], args[1])
		},
	}

	cmd.AddCommand(setCmd, removeCmd)
	return cmd
}

func runSetEnvOrSecret(opts *cliOptions, app, pair string, isSecret bool) error {
	key, val, ok := strings.Cut(pair, "=")
	if !ok || strings.TrimSpace(key) == "" {
		return fmt.Errorf("expected KEY=VALUE format, got %q", pair)
	}
	cli, _, err := opts.newClient()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	saved, err := cli.SetEnv(ctx, app, contracts.SetEnvVarRequest{
		Key:      strings.TrimSpace(key),
		Value:    val,
		IsSecret: isSecret,
	})
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeOutputJSON(saved)
	}
	if isSecret {
		fmt.Printf("Stored encrypted secret %q for %q\n", saved.Key, app)
	} else {
		fmt.Printf("Set env %q for %q\n", saved.Key, app)
	}
	return nil
}

func runDeleteEnvOrSecret(opts *cliOptions, app, key string) error {
	cli, _, err := opts.newClient()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := cli.DeleteEnv(ctx, app, key); err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeOutputJSON(map[string]any{"app": app, "removed": key})
	}
	fmt.Printf("Removed %q from %q\n", key, app)
	return nil
}

func newLogsCmd(opts *cliOptions) *cobra.Command {
	var (
		tail   int
		follow bool
	)
	cmd := &cobra.Command{
		Use:   "logs <app>",
		Short: "Show or stream real-time application and deployment logs",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			if !follow {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				res, err := cli.TailLogs(ctx, args[0], tail)
				if err != nil {
					return err
				}
				if opts.jsonOutput {
					return writeOutputJSON(res)
				}
				for _, e := range res.Items {
					printLogLine(e)
				}
				return nil
			}

			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return cli.StreamLogs(ctx, args[0], tail, func(e contracts.LogEntryDTO) {
				if opts.jsonOutput {
					_ = writeOutputJSON(e)
					return
				}
				printLogLine(e)
			})
		},
	}
	cmd.Flags().IntVarP(&tail, "tail", "n", 100, "Number of historical lines to display")
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "Stream live log entries via SSE")
	return cmd
}

func newMetricsCmd(opts *cliOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "metrics <app>",
		Short: "Inspect real-time CPU, memory, PID, and restart metrics for an application",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			m, err := cli.AppMetrics(ctx, args[0])
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(m)
			}
			fmt.Printf("Metrics for %q\n", args[0])
			fmt.Printf("  Status:   %s\n", m.Status)
			fmt.Printf("  PID:      %d\n", m.PID)
			fmt.Printf("  Port:     %d\n", m.Port)
			fmt.Printf("  Uptime:   %ds\n", m.UptimeSec)
			fmt.Printf("  Restarts: %d\n", m.RestartCount)
			fmt.Printf("  CPU:      %.2f%%\n", m.CPUPercent)
			fmt.Printf("  Memory:   %.2f MiB\n", float64(m.MemoryBytes)/(1024*1024))
			return nil
		},
	}
}

func printLogLine(e contracts.LogEntryDTO) {
	fmt.Printf("%s [%s] %s\n", e.Timestamp.Format("15:04:05"), e.Stream, e.Message)
}

func shortCommit(sha string) string {
	if len(sha) > 8 {
		return sha[:8]
	}
	if sha == "" {
		return "-"
	}
	return sha
}
