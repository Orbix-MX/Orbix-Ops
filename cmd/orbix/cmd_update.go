package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/updater"
	"github.com/orbix-deploy/orbix-deploy/internal/config"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

func attachUpdateCommands(root *cobra.Command, opts *cliOptions) {
	updateCmd := &cobra.Command{
		Use:   "update",
		Short: "Check, configure, and apply Orbix Deploy self-updates (orbixd, orbix, orbix-desktop)",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUpdateStatus(opts)
		},
	}

	updateCmd.AddCommand(
		newUpdateStatusCmd(opts),
		newUpdateCheckCmd(opts),
		newUpdateApplyCmd(opts),
		newUpdateConfigCmd(opts),
	)
	root.AddCommand(updateCmd)
}

func newUpdateStatusCmd(opts *cliOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show current self-update status, policy, and detected releases",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUpdateStatus(opts)
		},
	}
}

func runUpdateStatus(opts *cliOptions) error {
	cli, _, err := opts.newClient()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	st, err := cli.UpdateStatus(ctx)
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeOutputJSON(st)
	}
	printUpdateStatus(st)
	return nil
}

func newUpdateCheckCmd(opts *cliOptions) *cobra.Command {
	var (
		standalone bool
		repo       string
		channel    string
	)
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Check GitHub Releases immediately for a newer Orbix Deploy version",
		RunE: func(cmd *cobra.Command, args []string) error {
			if standalone {
				return runStandaloneCheck(opts, repo, channel)
			}
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()

			st, err := cli.CheckForUpdates(ctx)
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(st)
			}
			printUpdateStatus(st)
			return nil
		},
	}
	cmd.Flags().BoolVar(&standalone, "standalone", false, "Check GitHub Releases directly without connecting to orbixd")
	cmd.Flags().StringVar(&repo, "repo", core.DefaultUpdateRepo, "GitHub repository in owner/repo format (standalone mode)")
	cmd.Flags().StringVar(&channel, "channel", string(core.UpdateChannelStable), "Release channel: stable or prerelease (standalone mode)")
	return cmd
}

func newUpdateApplyCmd(opts *cliOptions) *cobra.Command {
	var (
		targetVersion string
		stageOnly     bool
		noRestart     bool
		standalone    bool
		repo          string
		channel       string
		forceYes      bool
	)
	cmd := &cobra.Command{
		Use:   "apply",
		Short: "Download, SHA-256 verify, and apply an Orbix Deploy release",
		RunE: func(cmd *cobra.Command, args []string) error {
			if standalone {
				return runStandaloneApply(opts, repo, channel, targetVersion, stageOnly, forceYes)
			}

			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}

			if !forceYes && !stageOnly {
				if opts.nonInteractive {
					return errors.New("applying an update requires --yes in non-interactive mode")
				}
				fmt.Print("Download, verify (SHA-256), and apply Orbix Deploy update? Type 'yes' to continue: ")
				reader := bufio.NewReader(os.Stdin)
				line, _ := reader.ReadString('\n')
				if strings.TrimSpace(strings.ToLower(line)) != "yes" {
					return errors.New("aborted")
				}
			}

			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
			defer cancel()

			restart := !noRestart
			res, err := cli.ApplyUpdate(ctx, contracts.ApplyUpdateRequest{
				TargetVersion: strings.TrimSpace(targetVersion),
				StageOnly:     stageOnly,
				Restart:       &restart,
			})
			if err != nil {
				return err
			}

			// If orbix CLI lives in a different directory than orbixd, also sync this CLI binary from the verified staged dir.
			cliSynced := false
			if !stageOnly && res.Status.StagedDir != "" {
				cliSynced = syncSeparateCLIBinary(ctx, res.Status.StagedDir, res.InstalledDir)
			}

			if opts.jsonOutput {
				return writeOutputJSON(map[string]any{
					"result":     res,
					"cli_synced": cliSynced,
				})
			}

			if res.ApplyMode == "" && !res.Status.UpdateAvailable {
				fmt.Printf("Orbix Deploy is already up to date (version %s).\n", res.Status.CurrentVersion)
				return nil
			}
			fmt.Printf("Update status: %s\n", strings.ToUpper(res.Status.State))
			if res.Status.StagedVersion != "" {
				fmt.Printf("  Version:        %s\n", res.Status.StagedVersion)
			}
			if res.Status.StagedSHA256 != "" {
				fmt.Printf("  Verified SHA256: %s\n", res.Status.StagedSHA256)
			}
			if res.ApplyMode != "" {
				fmt.Printf("  Apply Mode:     %s\n", res.ApplyMode)
			}
			if len(res.ReplacedFiles) > 0 {
				fmt.Printf("  Replaced:       %s (in %s)\n", strings.Join(res.ReplacedFiles, ", "), res.InstalledDir)
			}
			if cliSynced {
				fmt.Printf("  CLI binary:     updated local orbix executable from verified staging directory\n")
			}
			if res.RestartIssued {
				fmt.Println("  Daemon restart: scheduled (orbixd will restart automatically in ~2s)")
			} else if res.ManualCommand != "" {
				fmt.Printf("\nInstall directory is protected. Run the verified installer command:\n  %s\n", res.ManualCommand)
			} else if res.RestartRequired {
				fmt.Println("\nRestart orbixd to complete the upgrade.")
			}
			return nil
		},
	}

	f := cmd.Flags()
	f.StringVar(&targetVersion, "version", "", "Specific release version or tag to install (defaults to latest)")
	f.BoolVar(&stageOnly, "stage-only", false, "Download, SHA-256 verify, and extract to staging without replacing binaries")
	f.BoolVar(&noRestart, "no-restart", false, "Replace binaries without restarting orbixd service automatically")
	f.BoolVar(&standalone, "standalone", false, "Update the local orbix CLI binary directly from GitHub without orbixd")
	f.StringVar(&repo, "repo", core.DefaultUpdateRepo, "GitHub repository in owner/repo format (standalone mode)")
	f.StringVar(&channel, "channel", string(core.UpdateChannelStable), "Release channel: stable or prerelease (standalone mode)")
	f.BoolVarP(&forceYes, "yes", "y", false, "Confirm applying the update without prompting")
	return cmd
}

func newUpdateConfigCmd(opts *cliOptions) *cobra.Command {
	var (
		repo       string
		mode       string
		channel    string
		interval   time.Duration
		token      string
		clearToken bool
	)
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Configure self-update policy (repository, mode, channel, check interval, optional GitHub token)",
		RunE: func(cmd *cobra.Command, args []string) error {
			cli, _, err := opts.newClient()
			if err != nil {
				return err
			}

			req := contracts.UpdateConfigRequest{
				ClearToken: clearToken,
			}
			if cmd.Flags().Changed("repo") {
				req.Repo = &repo
			}
			if cmd.Flags().Changed("mode") {
				req.Mode = &mode
			}
			if cmd.Flags().Changed("channel") {
				req.Channel = &channel
			}
			if cmd.Flags().Changed("interval") {
				sec := int(interval.Seconds())
				req.CheckIntervalSec = &sec
			}
			if cmd.Flags().Changed("token") {
				req.GitHubToken = &token
			}

			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			st, err := cli.UpdateSelfUpdateConfig(ctx, req)
			if err != nil {
				return err
			}
			if opts.jsonOutput {
				return writeOutputJSON(st)
			}
			fmt.Println("Updated self-update configuration:")
			printUpdateStatus(st)
			return nil
		},
	}

	f := cmd.Flags()
	f.StringVar(&repo, "repo", "", "GitHub repository in owner/repo format (e.g. Orbix-MX/Orbix-Ops)")
	f.StringVar(&mode, "mode", "", "Update mode: manual (notify only), auto, or disabled")
	f.StringVar(&channel, "channel", "", "Release channel: stable or prerelease")
	f.DurationVar(&interval, "interval", 0, "Periodic check interval (e.g. 6h, 12h, 24h)")
	f.StringVar(&token, "token", "", "Optional GitHub token (stored encrypted at rest; never displayed)")
	f.BoolVar(&clearToken, "clear-token", false, "Remove stored GitHub token")
	return cmd
}

func runStandaloneCheck(opts *cliOptions, repo, channel string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	gh := updater.NewGitHubClient()
	token := strings.TrimSpace(os.Getenv(service.EnvUpdateToken))
	rel, err := gh.FetchRelease(ctx, repo, core.UpdateChannel(channel), "", token)
	if err != nil {
		if errors.Is(err, core.ErrNoReleasesPublished) {
			if opts.jsonOutput {
				return writeOutputJSON(map[string]any{
					"current_version":  core.Version,
					"update_available": false,
					"latest":           nil,
					"message":          err.Error(),
				})
			}
			fmt.Printf("CLI Version:     %s (%s/%s)\n", core.Version, runtime.GOOS, runtime.GOARCH)
			fmt.Printf("Latest Release:  none (no published releases in %s yet)\n", repo)
			return nil
		}
		return err
	}
	newer, _ := core.IsNewerVersion(core.Version, rel.Version)
	if opts.jsonOutput {
		return writeOutputJSON(map[string]any{
			"current_version":  core.Version,
			"update_available": newer,
			"latest":           rel,
		})
	}
	fmt.Printf("CLI Version:     %s (%s/%s)\n", core.Version, runtime.GOOS, runtime.GOARCH)
	fmt.Printf("Latest Release:  %s (%s)\n", rel.Version, rel.TagName)
	fmt.Printf("Asset:           %s (%d bytes)\n", rel.AssetName, rel.AssetSize)
	fmt.Printf("SHA-256:         %s\n", rel.ExpectedSHA256)
	if newer {
		fmt.Printf("\nUpdate available! Run 'orbix update apply --standalone --yes' to upgrade this CLI binary.\n")
	} else {
		fmt.Println("\nCLI is already up to date.")
	}
	return nil
}

func runStandaloneApply(opts *cliOptions, repo, channel, targetVersion string, stageOnly, forceYes bool) error {
	if !forceYes && !stageOnly {
		if opts.nonInteractive {
			return errors.New("standalone apply requires --yes in non-interactive mode")
		}
		fmt.Print("Download, SHA-256 verify, and replace the local orbix CLI binary? Type 'yes' to continue: ")
		reader := bufio.NewReader(os.Stdin)
		line, _ := reader.ReadString('\n')
		if strings.TrimSpace(strings.ToLower(line)) != "yes" {
			return errors.New("aborted")
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	gh := updater.NewGitHubClient()
	token := strings.TrimSpace(os.Getenv(service.EnvUpdateToken))
	rel, err := gh.FetchRelease(ctx, repo, core.UpdateChannel(channel), targetVersion, token)
	if err != nil {
		return err
	}

	cfg, err := config.Load(opts.dataDir)
	updatesDir := filepath.Join(os.TempDir(), "orbix-updates")
	if err == nil && cfg.DataDir != "" {
		updatesDir = filepath.Join(cfg.DataDir, "updates")
	}

	archivePath, actualSHA, err := gh.DownloadVerified(ctx, rel, filepath.Join(updatesDir, "downloads"), token)
	if err != nil {
		return err
	}
	defer os.Remove(archivePath)

	stagedDir, manifest, err := updater.StageVerifiedArchive(archivePath, updatesDir, rel.Version, actualSHA)
	if err != nil {
		return err
	}

	binName := "orbix"
	if runtime.GOOS == "windows" {
		binName = "orbix.exe"
	}

	if !stageOnly {
		exePath, err := os.Executable()
		if err != nil {
			return err
		}
		if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
			exePath = resolved
		}
		if err := updater.ReplaceSingleBinary(ctx, stagedDir, binName, exePath, false); err != nil {
			return err
		}
	}

	if opts.jsonOutput {
		return writeOutputJSON(map[string]any{
			"version":    manifest.Version,
			"sha256":     manifest.SHA256,
			"staged_dir": stagedDir,
			"stage_only": stageOnly,
		})
	}
	if stageOnly {
		fmt.Printf("Staged verified release %s in %s (SHA-256: %s)\n", manifest.Version, stagedDir, manifest.SHA256)
		return nil
	}
	fmt.Printf("Updated orbix CLI to %s (SHA-256: %s)\n", manifest.Version, manifest.SHA256)
	return nil
}

func syncSeparateCLIBinary(ctx context.Context, stagedDir, daemonInstallDir string) bool {
	exePath, err := os.Executable()
	if err != nil {
		return false
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = resolved
	}
	cliDir := filepath.Clean(filepath.Dir(exePath))
	if daemonInstallDir != "" && strings.EqualFold(cliDir, filepath.Clean(daemonInstallDir)) {
		return false
	}
	binName := "orbix"
	if runtime.GOOS == "windows" {
		binName = "orbix.exe"
	}
	return updater.ReplaceSingleBinary(ctx, stagedDir, binName, exePath, false) == nil
}

func printUpdateStatus(st contracts.UpdateStatusDTO) {
	cliInfo := core.CurrentBuildInfo()
	fmt.Printf("Orbix Deploy Self-Update Status\n")
	fmt.Printf("  Daemon Version:  %s (%s/%s)\n", st.CurrentVersion, st.OS, st.Arch)
	fmt.Printf("  CLI Version:     %s\n", cliInfo.Version)
	fmt.Printf("  Repository:      %s (channel: %s, mode: %s, interval: %ds)\n",
		st.Policy.Repo, st.Policy.Channel, st.Policy.Mode, st.Policy.CheckIntervalSec)
	fmt.Printf("  GitHub Token:    %v\n", st.TokenConfigured)
	fmt.Printf("  State:           %s\n", strings.ToUpper(st.State))
	fmt.Printf("  Apply Mode:      %s (can_self_apply=%v)\n", st.ApplyMode, st.CanSelfApply)
	if st.Latest != nil {
		fmt.Printf("  Latest Release:  %s (%s)\n", st.Latest.Version, st.Latest.TagName)
		fmt.Printf("  Release Asset:   %s (%d bytes)\n", st.Latest.AssetName, st.Latest.AssetSize)
		if st.Latest.ExpectedSHA256 != "" {
			fmt.Printf("  Expected SHA256: %s\n", st.Latest.ExpectedSHA256)
		}
		if st.Latest.HTMLURL != "" {
			fmt.Printf("  Release URL:     %s\n", st.Latest.HTMLURL)
		}
	} else if st.LastCheckedAt != nil && st.LastError == "" {
		fmt.Printf("  Latest Release:  none (no published releases in %s yet)\n", st.Policy.Repo)
	}
	if st.LastCheckedAt != nil {
		fmt.Printf("  Last Checked:    %s\n", st.LastCheckedAt.Format(time.RFC3339))
	}
	if st.StagedVersion != "" {
		fmt.Printf("  Staged Version:  %s (%s)\n", st.StagedVersion, st.StagedDir)
	}
	if st.LastError != "" {
		fmt.Printf("  Last Error:      %s\n", st.LastError)
	}
	if st.ManualCommand != "" {
		fmt.Printf("\nManual upgrade command:\n  %s\n", st.ManualCommand)
	} else if st.UpdateAvailable && st.Latest != nil {
		fmt.Printf("\nUpdate available: %s -> %s. Run 'orbix update apply' to upgrade.\n", st.CurrentVersion, st.Latest.Version)
	} else if st.RestartRequired {
		fmt.Printf("\nUpdate applied on disk. Restart orbixd to run the new version.\n")
	}
}
