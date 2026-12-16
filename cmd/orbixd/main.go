package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/git"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/process"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/proxy/caddy"
	rt "github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime/golang"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime/python"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/secrets"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/tools"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/tunnel"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/updater"
	"github.com/orbix-deploy/orbix-deploy/internal/api"
	"github.com/orbix-deploy/orbix-deploy/internal/config"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
	"github.com/orbix-deploy/orbix-deploy/internal/platform"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version", "--version", "-v":
			b := core.CurrentBuildInfo()
			fmt.Printf("orbixd %s (%s, %s, %s/%s)\n", b.Version, b.Commit, b.GoVersion, b.OS, b.Arch)
			return
		case "service":
			if err := handleServiceCommand(os.Args[2:]); err != nil {
				fmt.Fprintf(os.Stderr, "orbixd service: %v\n", err)
				os.Exit(1)
			}
			return
		case "serve":
			os.Args = append([]string{os.Args[0]}, os.Args[2:]...)
		}
	}

	var (
		dataDir     string
		adminAddr   string
		webhookAddr string
		logLevel    string
	)
	flag.StringVar(&dataDir, "data-dir", "", "Path to Orbix Deploy data directory")
	flag.StringVar(&adminAddr, "admin-addr", "", "Loopback listen address for Admin API (e.g. 127.0.0.1:9090)")
	flag.StringVar(&webhookAddr, "webhook-addr", "", "Loopback listen address for isolated Webhook Ingress (e.g. 127.0.0.1:9091)")
	flag.StringVar(&logLevel, "log-level", "", "Log level (debug, info, warn, error)")
	flag.Parse()

	isWinSvc := platform.IsWindowsService()
	if isWinSvc && dataDir == "" {
		dataDir = platform.DefaultServiceDataDir()
	}

	// Ensure unattended Windows Service boot initializes config/token automatically on first start.
	if isWinSvc {
		if _, err := config.Init(dataDir, adminAddr); err != nil {
			os.Exit(1)
		}
	}

	cfg, err := config.Load(dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "orbixd: load config: %v\n", err)
		os.Exit(1)
	}
	if adminAddr != "" {
		cfg.AdminAddr = adminAddr
	}
	if webhookAddr != "" {
		cfg.WebhookAddr = webhookAddr
	}
	if logLevel != "" {
		cfg.LogLevel = logLevel
	}

	if err := ensureLoopbackBind(cfg.AdminAddr); err != nil {
		fmt.Fprintf(os.Stderr, "orbixd: invalid admin-addr %q: %v\n", cfg.AdminAddr, err)
		os.Exit(1)
	}
	if err := ensureLoopbackBind(cfg.WebhookAddr); err != nil {
		fmt.Fprintf(os.Stderr, "orbixd: invalid webhook-addr %q: %v\n", cfg.WebhookAddr, err)
		os.Exit(1)
	}

	var logOut io.Writer = os.Stdout
	var logFile *os.File
	if isWinSvc {
		_ = os.MkdirAll(cfg.LogsDir(), 0o750)
		if f, ferr := os.OpenFile(filepath.Join(cfg.LogsDir(), "orbixd.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640); ferr == nil {
			logFile = f
			logOut = f
		}
	}
	if logFile != nil {
		defer logFile.Close()
	}
	logger := newLogger(cfg.LogLevel, logOut)

	if isWinSvc {
		if err := platform.RunAsService(func(ctx context.Context) error {
			return runDaemon(ctx, cfg, logger)
		}); err != nil {
			logger.Error("windows service exited with error", slog.String("error", err.Error()))
			os.Exit(1)
		}
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := runDaemon(ctx, cfg, logger); err != nil {
		logger.Error("orbixd exited with error", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func runDaemon(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	token, err := config.LoadToken(cfg)
	if err != nil {
		return fmt.Errorf("admin token unavailable: %w", err)
	}

	db, err := sqlite.Open(ctx, cfg.DBPath())
	if err != nil {
		return fmt.Errorf("open sqlite database (%s): %w", cfg.DBPath(), err)
	}
	defer func() {
		if cerr := db.Close(); cerr != nil {
			logger.Warn("error closing database", slog.String("error", cerr.Error()))
		}
	}()

	secretMgr, err := secrets.NewManager(cfg.DataDir)
	if err != nil {
		return fmt.Errorf("initialize secret manager: %w", err)
	}

	store := sqlite.NewStore(db)
	logMgr := logs.NewManager(cfg.LogsDir(), 0, 0)
	procMgr := process.NewManager(logMgr, logger)
	provisioner := tools.NewProvisioner(cfg.BinDir())
	caddyMgr := caddy.NewManager(caddy.ManagerConfig{
		AdminAddr:   cfg.CaddyAdminAddr,
		ProxyAddr:   cfg.CaddyProxyAddr,
		DataDir:     cfg.DataDir,
		Provisioner: provisioner,
		ProcManager: procMgr,
		Logger:      logger,
	})
	tunnelMgr := tunnel.NewManager(cfg.DataDir, provisioner, procMgr, logMgr, logger)
	gitClient := git.NewClient()
	runtimeReg := rt.NewRegistry(
		python.NewEngine(cfg.BinDir()),
		golang.NewEngine(),
	)

	appSvc := service.NewApplicationService(store, store, logger)
	sysSvc := service.NewSystemService(store, cfg.DataDir, cfg.AdminAddr)
	envSvc := service.NewEnvService(appSvc, store, secretMgr, store, logger)
	networkSvc := service.NewNetworkService(service.NetworkServiceConfig{
		Apps:          appSvc,
		EnvService:    envSvc,
		Repo:          store,
		ProcManager:   procMgr,
		CaddyManager:  caddyMgr,
		TunnelManager: tunnelMgr,
		Audit:         store,
		Logger:        logger,
	})
	deploySvc := service.NewDeploymentService(service.DeploymentServiceConfig{
		Apps:        appSvc,
		AppRepo:     store,
		EnvService:  envSvc,
		Repo:        store,
		GitClient:   gitClient,
		Runtimes:    runtimeReg,
		ProcManager: procMgr,
		LogManager:  logMgr,
		Proxy:       networkSvc,
		Audit:       store,
		ReleasesDir: cfg.ReleasesDir(),
		Logger:      logger,
	})
	jobWorker := service.NewJobWorker(store, deploySvc, logger)
	webhookSvc := service.NewWebhookService(service.WebhookServiceConfig{
		Apps:        appSvc,
		AppRepo:     store,
		EnvService:  envSvc,
		Repo:        store,
		Worker:      jobWorker,
		Network:     networkSvc,
		WebhookAddr: cfg.WebhookAddr,
		Audit:       store,
		Logger:      logger,
	})
	updateSvc := service.NewUpdateService(service.UpdateServiceConfig{
		Store:   store,
		Secrets: envSvc,
		Audit:   store,
		Fetcher: updater.NewGitHubClient(),
		Applier: updater.NewApplier(),
		DataDir: cfg.DataDir,
		Logger:  logger,
	})

	// Reconcile state and recover persistent apps, proxy routes, and tunnel on boot.
	// StartBootRecovery reconciles SQLite synchronously and runs app recovery with retry backoff
	// asynchronously so the Admin API becomes reachable immediately after OS reboot.
	deploySvc.StartBootRecovery(ctx, func(rctx context.Context) {
		if err := networkSvc.SyncCaddyRoutes(rctx); err != nil {
			logger.Warn("failed to sync caddy routes after boot app recovery", slog.String("error", err.Error()))
		}
	})
	networkSvc.StartConfiguredTunnelOnBoot(ctx)
	jobWorker.Start(ctx)
	updateSvc.Start(ctx)

	adminAPI := api.NewAdminServer(api.AdminServerDeps{
		AdminToken: token,
		Apps:       appSvc,
		System:     sysSvc,
		Env:        envSvc,
		Deploy:     deploySvc,
		Network:    networkSvc,
		Webhooks:   webhookSvc,
		Updates:    updateSvc,
		Runtimes:   runtimeReg,
		Logs:       logMgr,
		Logger:     logger,
	})
	webhookAPI := api.NewWebhookServer(webhookSvc, logger)

	httpSrv := &http.Server{
		Addr:              cfg.AdminAddr,
		Handler:           adminAPI.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	webhookSrv := &http.Server{
		Addr:              cfg.WebhookAddr,
		Handler:           webhookAPI.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ln, err := net.Listen("tcp", cfg.AdminAddr)
	if err != nil {
		return fmt.Errorf("bind admin API listener (%s): %w", cfg.AdminAddr, err)
	}
	whLn, err := net.Listen("tcp", cfg.WebhookAddr)
	if err != nil {
		_ = ln.Close()
		return fmt.Errorf("bind webhook ingress listener (%s): %w", cfg.WebhookAddr, err)
	}

	logger.Info("orbixd started",
		slog.String("version", core.Version),
		slog.String("admin_addr", ln.Addr().String()),
		slog.String("webhook_addr", whLn.Addr().String()),
		slog.String("caddy_proxy_addr", cfg.CaddyProxyAddr),
		slog.String("data_dir", cfg.DataDir),
		slog.String("db_path", cfg.DBPath()),
	)

	errCh := make(chan error, 2)
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()
	go func() {
		if err := webhookSrv.Serve(whLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received; stopping updater, worker, managed applications, proxy, tunnel, and HTTP listeners")
		updateSvc.Stop()
		jobWorker.Stop()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		procMgr.ShutdownAll(shutdownCtx)
		_ = webhookSrv.Shutdown(shutdownCtx)
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("graceful shutdown failed: %w", err)
		}
		logger.Info("orbixd stopped cleanly")
		return nil
	case err := <-errCh:
		return err
	}
}

func handleServiceCommand(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: orbixd service <install|uninstall|start|stop|status> [--data-dir PATH] [--admin-addr ADDR]")
	}
	sub := args[0]
	fs := flag.NewFlagSet("service "+sub, flag.ContinueOnError)
	var dataDir, adminAddr string
	fs.StringVar(&dataDir, "data-dir", "", "Persistent data directory")
	fs.StringVar(&adminAddr, "admin-addr", "", "Admin API loopback address")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}

	switch sub {
	case "install":
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		if dataDir == "" {
			dataDir = platform.DefaultServiceDataDir()
		}
		if _, err := config.Init(dataDir, adminAddr); err != nil {
			return fmt.Errorf("initialize service data dir: %w", err)
		}
		if err := platform.InstallService(exe, dataDir, adminAddr); err != nil {
			return err
		}
		fmt.Printf("Installed service %q (data_dir=%s)\n", platform.ServiceName, dataDir)
		return nil
	case "uninstall":
		if err := platform.UninstallService(); err != nil {
			return err
		}
		fmt.Printf("Uninstalled service %q (persistent data preserved)\n", platform.ServiceName)
		return nil
	case "start":
		if err := platform.StartService(); err != nil {
			return err
		}
		fmt.Printf("Started service %q\n", platform.ServiceName)
		return nil
	case "stop":
		if err := platform.StopService(); err != nil {
			return err
		}
		fmt.Printf("Stopped service %q\n", platform.ServiceName)
		return nil
	case "status":
		st, err := platform.QueryServiceStatus()
		if err != nil {
			return err
		}
		fmt.Printf("Service %q status: %s\n", platform.ServiceName, st)
		return nil
	default:
		return fmt.Errorf("unknown service subcommand %q", sub)
	}
}

func ensureLoopbackBind(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return errors.New("listener must bind strictly to a loopback address (127.0.0.1, ::1, or localhost)")
	}
	return nil
}

func newLogger(level string, out io.Writer) *slog.Logger {
	var lvl slog.Level
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		lvl = slog.LevelDebug
	case "warn", "warning":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	return slog.New(slog.NewJSONHandler(out, &slog.HandlerOptions{Level: lvl}))
}
