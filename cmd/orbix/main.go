package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/tools"
	"github.com/orbix-deploy/orbix-deploy/internal/config"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
	"github.com/orbix-deploy/orbix-deploy/pkg/client"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

type cliOptions struct {
	dataDir        string
	adminAddr      string
	jsonOutput     bool
	verbose        bool
	nonInteractive bool
}

func main() {
	opts := &cliOptions{}
	root := newRootCmd(opts)
	if err := root.Execute(); err != nil {
		if opts.jsonOutput {
			_ = json.NewEncoder(os.Stderr).Encode(map[string]string{"error": err.Error()})
		} else {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		}
		os.Exit(1)
	}
}

func newRootCmd(opts *cliOptions) *cobra.Command {
	root := &cobra.Command{
		Use:           "orbix",
		Short:         "Orbix Deploy CLI — Self-hosted PaaS for native apps & AI agents",
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	pf := root.PersistentFlags()
	pf.StringVar(&opts.dataDir, "data-dir", "", "Path to Orbix Deploy data directory (overrides ORBIX_DATA_DIR)")
	pf.StringVar(&opts.adminAddr, "admin-addr", "", "Admin API address (overrides config/ORBIX_ADMIN_ADDR)")
	pf.BoolVar(&opts.jsonOutput, "json", false, "Output machine-readable JSON")
	pf.BoolVar(&opts.verbose, "verbose", false, "Enable verbose output")
	pf.BoolVar(&opts.nonInteractive, "non-interactive", false, "Fail instead of prompting for confirmation")

	appsCmd := newAppsCmd(opts)
	root.AddCommand(
		newVersionCmd(opts),
		newInitCmd(opts),
		newDoctorCmd(opts),
		newStatusCmd(opts),
		appsCmd,
	)
	deploymentsCmd := attachPhase2Commands(root, appsCmd, opts)
	attachPhase3Commands(root, opts)
	attachPhase4Commands(root, appsCmd, deploymentsCmd, opts)
	attachUpdateCommands(root, opts)
	attachWebCommands(root, opts)
	attachAgentCommands(root, appsCmd, opts)
	return root
}

func (o *cliOptions) newClient() (*client.Client, config.Config, error) {
	cfg, err := config.Load(o.dataDir)
	if err != nil {
		return nil, config.Config{}, err
	}
	if o.adminAddr != "" {
		cfg.AdminAddr = o.adminAddr
	}
	token, err := config.LoadToken(cfg)
	if err != nil {
		return nil, cfg, err
	}
	return client.New(cfg.AdminAddr, token, client.WithClientName("cli")), cfg, nil
}

func writeOutputJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func newVersionCmd(opts *cliOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Show Orbix Deploy CLI build version",
		RunE: func(cmd *cobra.Command, args []string) error {
			info := core.CurrentBuildInfo()
			if opts.jsonOutput {
				return writeOutputJSON(info)
			}
			fmt.Printf("orbix %s (commit=%s, go=%s, platform=%s/%s)\n",
				info.Version, info.Commit, info.GoVersion, info.OS, info.Arch)
			return nil
		},
	}
}

func newInitCmd(opts *cliOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "Initialize Orbix Deploy local data directory, configuration, and Admin API token",
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := config.Init(opts.dataDir, opts.adminAddr)
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(map[string]any{
					"data_dir":      res.Config.DataDir,
					"admin_addr":    res.Config.AdminAddr,
					"config_path":   res.ConfigPath,
					"token_path":    res.TokenPath,
					"token_created": res.TokenCreated,
				})
			}
			fmt.Printf("Initialized Orbix Deploy\n")
			fmt.Printf("  Data dir:   %s\n", res.Config.DataDir)
			fmt.Printf("  Config:     %s\n", res.ConfigPath)
			fmt.Printf("  Admin API:  http://%s\n", res.Config.AdminAddr)
			if res.TokenCreated {
				fmt.Printf("  Auth token: created at %s\n", res.TokenPath)
			} else {
				fmt.Printf("  Auth token: existing token preserved at %s\n", res.TokenPath)
			}
			fmt.Printf("\nNext step: start the daemon with 'orbixd serve' and verify with 'orbix status'.\n")
			return nil
		},
	}
}

type doctorCheck struct {
	Name     string `json:"name"`
	Status   string `json:"status"` // ok, warn, missing
	Required bool   `json:"required"`
	Detail   string `json:"detail"`
}

func newDoctorCmd(opts *cliOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Inspect host prerequisites, managed tooling, configuration, and daemon connectivity",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, cfgErr := config.Load(opts.dataDir)
			binDir := ""
			if cfgErr == nil {
				binDir = cfg.BinDir()
			}
			prov := tools.NewProvisioner(binDir)

			checks := []doctorCheck{
				checkBinary(prov, "git", true, "--version"),
				checkBinary(prov, "go", false, "version"),
				checkBinary(prov, "uv", false, "--version"),
				checkBinary(prov, "caddy", false, "version"),
				checkBinary(prov, "cloudflared", false, "--version"),
			}

			if cfgErr != nil {
				checks = append(checks, doctorCheck{Name: "config", Status: "missing", Required: true, Detail: cfgErr.Error()})
			} else {
				if opts.adminAddr != "" {
					cfg.AdminAddr = opts.adminAddr
				}
				if _, err := os.Stat(cfg.TokenFilePath()); err != nil {
					checks = append(checks, doctorCheck{
						Name:     "admin-token",
						Status:   "missing",
						Required: true,
						Detail:   fmt.Sprintf("not found at %s (run 'orbix init')", cfg.TokenFilePath()),
					})
				} else {
					checks = append(checks, doctorCheck{
						Name:     "admin-token",
						Status:   "ok",
						Required: true,
						Detail:   cfg.TokenFilePath(),
					})
					if cli, _, err := opts.newClient(); err == nil {
						ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
						defer cancel()
						if h, err := cli.Health(ctx); err == nil && h.DBOK {
							checks = append(checks, doctorCheck{
								Name:     "orbixd",
								Status:   "ok",
								Required: false,
								Detail:   fmt.Sprintf("reachable at %s (version %s)", cfg.AdminAddr, h.Version),
							})
						} else {
							checks = append(checks, doctorCheck{
								Name:     "orbixd",
								Status:   "warn",
								Required: false,
								Detail:   fmt.Sprintf("not running at %s (start with 'orbixd serve')", cfg.AdminAddr),
							})
						}
					}
				}
			}

			if opts.jsonOutput {
				return writeOutputJSON(map[string]any{"checks": checks})
			}

			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "CHECK\tSTATUS\tDETAIL")
			for _, c := range checks {
				fmt.Fprintf(w, "%s\t%s\t%s\n", c.Name, strings.ToUpper(c.Status), c.Detail)
			}
			_ = w.Flush()
			return nil
		},
	}
}

func checkBinary(prov *tools.Provisioner, name string, required bool, versionArg string) doctorCheck {
	path, ok := prov.Resolve(name)
	if !ok {
		status := "warn"
		detail := "not found (auto-provisioned on demand for caddy/cloudflared)"
		if required {
			status = "missing"
			detail = "required binary not found in PATH"
		}
		return doctorCheck{Name: name, Status: status, Required: required, Detail: detail}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, versionArg).CombinedOutput()
	if err != nil {
		return doctorCheck{Name: name, Status: "ok", Required: required, Detail: path}
	}
	firstLine := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	return doctorCheck{Name: name, Status: "ok", Required: required, Detail: firstLine}
}

func newStatusCmd(opts *cliOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Check orbixd daemon health and host summary",
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			health, err := cli.Health(ctx)
			if err != nil {
				return err
			}
			info, err := cli.SystemInfo(ctx)
			if err != nil {
				return err
			}

			if opts.jsonOutput {
				return writeOutputJSON(map[string]any{
					"health": health,
					"system": info,
				})
			}

			fmt.Printf("Orbix Daemon Status: %s (DB OK: %v)\n", strings.ToUpper(health.Status), health.DBOK)
			fmt.Printf("  Version:      %s (%s/%s)\n", info.Version, info.OS, info.Arch)
			fmt.Printf("  Hostname:     %s\n", info.Hostname)
			fmt.Printf("  Admin API:    http://%s\n", info.AdminAddr)
			fmt.Printf("  Data Dir:     %s\n", info.DataDir)
			fmt.Printf("  Uptime:       %ds\n", info.UptimeSec)
			fmt.Printf("  Applications: %d\n", info.ApplicationCount)
			fmt.Printf("  Host CPU:     %d cores\n", info.CPUCores)
			fmt.Printf("  Host Memory:  %.1f%% used (%.2f GiB total)\n", info.MemoryUsedPercent, float64(info.MemoryTotalBytes)/(1024*1024*1024))
			fmt.Printf("  Host Disk:    %.1f%% used (%.2f GiB total)\n", info.DiskUsedPercent, float64(info.DiskTotalBytes)/(1024*1024*1024))
			for _, g := range info.GPUs {
				fmt.Printf("  GPU #%d:       %s (%.0f%% util, %d/%d MiB VRAM, %.0f°C)\n", g.Index, g.Name, g.UtilizationPct, g.MemoryUsedMB, g.MemoryTotalMB, g.TemperatureC)
			}
			if upd, uerr := cli.UpdateStatus(ctx); uerr == nil && upd.UpdateAvailable && upd.Latest != nil {
				fmt.Printf("\nUpdate available: v%s (current: %s). Run 'orbix update apply' to upgrade.\n", upd.Latest.Version, info.Version)
			}
			return nil
		},
	}
}

func newAppsCmd(opts *cliOptions) *cobra.Command {
	appsCmd := &cobra.Command{
		Use:   "apps",
		Short: "Manage deployed applications",
	}

	appsCmd.AddCommand(
		newAppsListCmd(opts),
		newAppsCreateCmd(opts),
		newAppsUpdateCmd(opts),
		newAppsInspectCmd(opts),
		newAppsDeleteCmd(opts),
	)
	return appsCmd
}

func newAppsListCmd(opts *cliOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List all registered applications",
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			res, err := cli.ListApps(ctx)
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(res)
			}
			if res.Total == 0 {
				fmt.Println("No applications registered yet. Create one with 'orbix apps create'.")
				return nil
			}
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "NAME\tRUNTIME\tBRANCH\tSTRATEGY\tSTATUS\tDESIRED\tPORT\tSOURCE")
			for _, app := range res.Items {
				branch := app.Branch
				source := app.RepoURL
				if app.SourceType == "local" {
					branch = "-"
					source = "local:" + app.LocalPath
				}
				status := app.Status
				if status == "" {
					status = "stopped"
				}
				if app.IsDraft {
					if app.DeployReady {
						status = "draft"
					} else {
						status = "draft (invalid)"
					}
				}
				portStr := "-"
				if app.Port > 0 {
					portStr = fmt.Sprintf("%d", app.Port)
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
					app.Name, app.RuntimeType, branch, app.DeployStrategy, status, app.DesiredState, portStr, source)
			}
			return w.Flush()
		},
	}
}

func newAppsCreateCmd(opts *cliOptions) *cobra.Command {
	var (
		name           string
		description    string
		sourceType     string
		localPath      string
		repoURL        string
		branch         string
		runtimeType    string
		runtimeVersion string
		workingDir     string
		installCmd     string
		buildCmd       string
		startCmd       string
		strategy       string
		port           int
		healthPath     string
		autoDeploy     bool
		draft          bool
	)

	cmd := &cobra.Command{
		Use:   "create",
		Short: "Register a new application (or save as draft) from a Git repository or a local folder",
		RunE: func(cmd *cobra.Command, args []string) error {
			resolvedSource := strings.TrimSpace(strings.ToLower(sourceType))
			if resolvedSource == "" {
				if strings.TrimSpace(localPath) != "" {
					resolvedSource = "local"
				} else {
					resolvedSource = "git"
				}
			}

			switch resolvedSource {
			case "local":
				if !draft && strings.TrimSpace(localPath) == "" {
					return errors.New("--local-path is required when --source=local (or pass --draft)")
				}
				if strings.TrimSpace(repoURL) != "" {
					return errors.New("specify either --repo or --local-path, not both")
				}
				if autoDeploy {
					return errors.New("--auto-deploy is not supported for local folder applications")
				}
				if cmd.Flags().Changed("branch") {
					return errors.New("--branch is not supported for local folder applications")
				}
				if strings.TrimSpace(localPath) != "" {
					absPath, err := filepath.Abs(strings.TrimSpace(localPath))
					if err != nil {
						return fmt.Errorf("resolve --local-path: %w", err)
					}
					localPath = absPath
				}
				branch = ""
			case "git":
				if !draft && strings.TrimSpace(repoURL) == "" {
					return errors.New("either --repo or --local-path is required (or pass --draft)")
				}
				if strings.TrimSpace(localPath) != "" {
					return errors.New("specify either --repo or --local-path, not both")
				}
			default:
				return fmt.Errorf("invalid --source %q: must be 'git' or 'local'", sourceType)
			}

			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			req := contracts.CreateApplicationRequest{
				Name:           name,
				Description:    description,
				SourceType:     resolvedSource,
				LocalPath:      localPath,
				RepoURL:        repoURL,
				Branch:         branch,
				RuntimeType:    runtimeType,
				RuntimeVersion: runtimeVersion,
				WorkingDir:     workingDir,
				InstallCmd:     installCmd,
				BuildCmd:       buildCmd,
				StartCmd:       startCmd,
				DeployStrategy: strategy,
				DesiredPort:    port,
				AutoDeploy:     autoDeploy,
				IsDraft:        draft,
			}
			if healthPath != "" {
				req.HealthCheck = &contracts.HealthCheckDTO{Path: healthPath}
			}

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			app, err := cli.CreateApp(ctx, req)
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(app)
			}
			if app.IsDraft {
				fmt.Printf("Saved draft application %q (id=%s, source=%s, deploy_ready=%v)\n",
					app.Name, app.ID, app.SourceType, app.DeployReady)
				for _, ve := range app.ValidationErrors {
					fmt.Printf("  - pending [%s]: %s\n", ve.Field, ve.Message)
				}
				return nil
			}
			fmt.Printf("Created application %q (id=%s, source=%s, runtime=%s, strategy=%s)\n",
				app.Name, app.ID, app.SourceType, app.RuntimeType, app.DeployStrategy)
			return nil
		},
	}

	f := cmd.Flags()
	f.StringVar(&name, "name", "", "Unique application name (required)")
	f.StringVar(&sourceType, "source", "", "Application source type (git, local; inferred from --repo or --local-path)")
	f.StringVar(&localPath, "local-path", "", "Local directory path on the host to deploy from (omits GitHub/Azure settings)")
	f.StringVar(&repoURL, "repo", "", "Git repository HTTPS URL")
	f.StringVar(&description, "description", "", "Application description")
	f.StringVar(&branch, "branch", "main", "Git branch to deploy (git source only)")
	f.StringVar(&runtimeType, "runtime", "auto", "Runtime type (auto, python, go, node)")
	f.StringVar(&runtimeVersion, "runtime-version", "", "Optional pinned runtime version (e.g. 3.12)")
	f.StringVar(&workingDir, "working-dir", ".", "Relative working directory inside source folder or repository")
	f.StringVar(&installCmd, "install-cmd", "", "Custom dependency install command")
	f.StringVar(&buildCmd, "build-cmd", "", "Custom build command")
	f.StringVar(&startCmd, "start-cmd", "", "Custom start command")
	f.StringVar(&strategy, "strategy", "blue-green", "Deployment strategy (blue-green, recreate)")
	f.IntVar(&port, "port", 0, "Fixed internal port (0 for auto-assign)")
	f.StringVar(&healthPath, "health-path", "/health", "HTTP health check path")
	f.BoolVar(&autoDeploy, "auto-deploy", false, "Enable automatic webhook deployment (git source only)")
	f.BoolVar(&draft, "draft", false, "Save as draft (allows incomplete configuration; cannot be deployed until valid)")
	_ = cmd.MarkFlagRequired("name")
	return cmd
}

func newAppsUpdateCmd(opts *cliOptions) *cobra.Command {
	var (
		description    string
		sourceType     string
		localPath      string
		repoURL        string
		branch         string
		runtimeType    string
		runtimeVersion string
		workingDir     string
		installCmd     string
		buildCmd       string
		startCmd       string
		strategy       string
		port           int
		healthPath     string
		autoDeploy     bool
		draft          bool
		publish        bool
		restartPolicy  string
		keepReleases   int
	)

	cmd := &cobra.Command{
		Use:     "update <name-or-id>",
		Aliases: []string{"edit"},
		Short:   "Edit an application's configuration or complete a draft",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if draft && publish {
				return errors.New("specify either --draft or --publish, not both")
			}

			req := contracts.UpdateApplicationRequest{}
			f := cmd.Flags()
			if f.Changed("description") {
				req.Description = &description
			}
			if f.Changed("source") {
				st := strings.TrimSpace(strings.ToLower(sourceType))
				req.SourceType = &st
			}
			if f.Changed("local-path") {
				lp := strings.TrimSpace(localPath)
				if lp != "" {
					absPath, err := filepath.Abs(lp)
					if err != nil {
						return fmt.Errorf("resolve --local-path: %w", err)
					}
					lp = absPath
				}
				req.LocalPath = &lp
			}
			if f.Changed("repo") {
				req.RepoURL = &repoURL
			}
			if f.Changed("branch") {
				req.Branch = &branch
			}
			if f.Changed("runtime") {
				req.RuntimeType = &runtimeType
			}
			if f.Changed("runtime-version") {
				req.RuntimeVersion = &runtimeVersion
			}
			if f.Changed("working-dir") {
				req.WorkingDir = &workingDir
			}
			if f.Changed("install-cmd") {
				req.InstallCmd = &installCmd
			}
			if f.Changed("build-cmd") {
				req.BuildCmd = &buildCmd
			}
			if f.Changed("start-cmd") {
				req.StartCmd = &startCmd
			}
			if f.Changed("strategy") {
				req.DeployStrategy = &strategy
			}
			if f.Changed("port") {
				req.DesiredPort = &port
			}
			if f.Changed("health-path") {
				req.HealthCheck = &contracts.HealthCheckDTO{Path: healthPath}
			}
			if f.Changed("auto-deploy") {
				req.AutoDeploy = &autoDeploy
			}
			if f.Changed("restart-policy") {
				req.RestartPolicy = &restartPolicy
			}
			if f.Changed("keep-releases") {
				req.KeepReleases = &keepReleases
			}
			if draft {
				v := true
				req.IsDraft = &v
			} else if publish {
				v := false
				req.IsDraft = &v
			}

			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			app, err := cli.UpdateApp(ctx, args[0], req)
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(app)
			}
			fmt.Printf("Updated application %q (draft=%v, deploy_ready=%v)\n", app.Name, app.IsDraft, app.DeployReady)
			for _, ve := range app.ValidationErrors {
				fmt.Printf("  - pending [%s]: %s\n", ve.Field, ve.Message)
			}
			return nil
		},
	}

	f := cmd.Flags()
	f.StringVar(&sourceType, "source", "", "Application source type (git, local)")
	f.StringVar(&localPath, "local-path", "", "Local directory path on the host")
	f.StringVar(&repoURL, "repo", "", "Git repository HTTPS URL")
	f.StringVar(&description, "description", "", "Application description")
	f.StringVar(&branch, "branch", "", "Git branch to deploy")
	f.StringVar(&runtimeType, "runtime", "", "Runtime type (auto, python, go, node)")
	f.StringVar(&runtimeVersion, "runtime-version", "", "Optional pinned runtime version")
	f.StringVar(&workingDir, "working-dir", "", "Relative working directory")
	f.StringVar(&installCmd, "install-cmd", "", "Custom dependency install command")
	f.StringVar(&buildCmd, "build-cmd", "", "Custom build command")
	f.StringVar(&startCmd, "start-cmd", "", "Custom start command")
	f.StringVar(&strategy, "strategy", "", "Deployment strategy (blue-green, recreate)")
	f.IntVar(&port, "port", 0, "Fixed internal port (0 for auto-assign)")
	f.StringVar(&healthPath, "health-path", "", "HTTP health check path")
	f.BoolVar(&autoDeploy, "auto-deploy", false, "Enable automatic webhook deployment")
	f.StringVar(&restartPolicy, "restart-policy", "", "Restart policy (never, on-failure, always)")
	f.IntVar(&keepReleases, "keep-releases", 0, "Number of past releases to keep")
	f.BoolVar(&draft, "draft", false, "Keep application saved as draft")
	f.BoolVar(&publish, "publish", false, "Validate all fields and finalize draft")
	return cmd
}

func newAppsInspectCmd(opts *cliOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "inspect <name-or-id>",
		Short: "Inspect detailed configuration for an application",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			app, err := cli.GetApp(ctx, args[0])
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(app)
			}
			fmt.Printf("Application: %s\n", app.Name)
			fmt.Printf("  ID:              %s\n", app.ID)
			fmt.Printf("  Description:     %s\n", app.Description)
			if app.SourceType == "local" {
				fmt.Printf("  Source:          local\n")
				fmt.Printf("  Local Path:      %s\n", app.LocalPath)
			} else {
				fmt.Printf("  Source:          git\n")
				fmt.Printf("  Repository:      %s (branch: %s)\n", app.RepoURL, app.Branch)
			}
			fmt.Printf("  Runtime:         %s %s\n", app.RuntimeType, app.RuntimeVersion)
			fmt.Printf("  Working Dir:     %s\n", app.WorkingDir)
			fmt.Printf("  Deploy Strategy: %s\n", app.DeployStrategy)
			fmt.Printf("  Desired State:   %s\n", app.DesiredState)
			fmt.Printf("  Health Check:    %s (every %ds, timeout %ds, retries %d)\n",
				app.HealthCheck.Path, app.HealthCheck.IntervalSec, app.HealthCheck.TimeoutSec, app.HealthCheck.Retries)
			fmt.Printf("  Restart Policy:  %s\n", app.RestartPolicy)
			if app.SourceType != "local" {
				fmt.Printf("  Auto Deploy:     %v\n", app.AutoDeploy)
			}
			fmt.Printf("  Keep Releases:   %d\n", app.KeepReleases)
			fmt.Printf("  Draft:           %v\n", app.IsDraft)
			fmt.Printf("  Deploy Ready:    %v\n", app.DeployReady)
			if len(app.ValidationErrors) > 0 {
				fmt.Printf("  Validation Issues:\n")
				for _, ve := range app.ValidationErrors {
					fmt.Printf("    - %s: %s\n", ve.Field, ve.Message)
				}
			}
			fmt.Printf("  Created At:      %s\n", app.CreatedAt.Format(time.RFC3339))
			return nil
		},
	}
}

func newAppsDeleteCmd(opts *cliOptions) *cobra.Command {
	var forceYes bool
	cmd := &cobra.Command{
		Use:   "delete <name-or-id>",
		Short: "Delete an application registration",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			target := args[0]
			if !forceYes {
				if opts.nonInteractive {
					return errors.New("destructive action requires --yes in non-interactive mode")
				}
				fmt.Printf("Delete application %q? Type 'yes' to confirm: ", target)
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
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			if err := cli.DeleteApp(ctx, target); err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(map[string]any{"deleted": target})
			}
			fmt.Printf("Deleted application %q\n", target)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&forceYes, "yes", "y", false, "Confirm destructive deletion without prompting")
	return cmd
}
