package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/orbix-deploy/orbix-deploy/pkg/client"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

type ConnectionInfo struct {
	Connected bool   `json:"connected"`
	DataDir   string `json:"data_dir"`
	AdminAddr string `json:"admin_addr"`
	Error     string `json:"error,omitempty"`
}

// DesktopApp is a pure thin client over pkg/client.
// It NEVER embeds the deployment engine; closing it never stops orbixd or managed apps.
type DesktopApp struct {
	ctx context.Context

	mu      sync.RWMutex
	cli     *client.Client
	connCfg client.LocalConnectionConfig
	lastErr string

	streamMu     sync.Mutex
	streamCancel context.CancelFunc
	onLogEvent   func(entry contracts.LogEntryDTO)
}

func NewDesktopApp() *DesktopApp {
	return &DesktopApp{}
}

func (a *DesktopApp) Startup(ctx context.Context) {
	a.ctx = ctx
	cleanupDesktopBackups()
	writeDesktopLog("Startup invoked")
	a.onLogEvent = func(entry contracts.LogEntryDTO) {
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "orbix:log", entry)
		}
	}
	conn := a.Reconnect("", "")
	writeDesktopLog("initial daemon connection: connected=" + boolStr(conn.Connected) + " addr=" + conn.AdminAddr + " err=" + conn.Error)
}

func (a *DesktopApp) DomReady(ctx context.Context) {
	writeDesktopLog("DomReady invoked; showing and centering window")
	wailsRuntime.WindowUnminimise(ctx)
	wailsRuntime.WindowShow(ctx)
	wailsRuntime.WindowCenter(ctx)
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// Shutdown only cancels active UI log streams; orbixd and all apps keep running unaffected.
func (a *DesktopApp) Shutdown(_ context.Context) {
	a.StopLogStream()
}

func (a *DesktopApp) Reconnect(dataDir, adminAddr string) ConnectionInfo {
	cli, cfg, err := client.LoadLocalClient(dataDir, adminAddr, "desktop")
	a.mu.Lock()
	a.connCfg = cfg
	if err != nil {
		a.cli = nil
		a.lastErr = err.Error()
		a.mu.Unlock()
		return ConnectionInfo{
			Connected: false,
			DataDir:   cfg.DataDir,
			AdminAddr: cfg.AdminAddr,
			Error:     err.Error(),
		}
	}
	a.cli = cli
	a.lastErr = ""
	a.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, herr := cli.Health(ctx); herr != nil {
		a.mu.Lock()
		a.lastErr = herr.Error()
		a.mu.Unlock()
		return ConnectionInfo{
			Connected: false,
			DataDir:   cfg.DataDir,
			AdminAddr: cfg.AdminAddr,
			Error:     herr.Error(),
		}
	}
	return ConnectionInfo{
		Connected: true,
		DataDir:   cfg.DataDir,
		AdminAddr: cfg.AdminAddr,
	}
}

func (a *DesktopApp) GetConnectionInfo() ConnectionInfo {
	a.mu.RLock()
	cli := a.cli
	cfg := a.connCfg
	lastErr := a.lastErr
	a.mu.RUnlock()

	if cli == nil {
		return ConnectionInfo{
			Connected: false,
			DataDir:   cfg.DataDir,
			AdminAddr: cfg.AdminAddr,
			Error:     lastErr,
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := cli.Health(ctx); err != nil {
		return ConnectionInfo{
			Connected: false,
			DataDir:   cfg.DataDir,
			AdminAddr: cfg.AdminAddr,
			Error:     err.Error(),
		}
	}
	return ConnectionInfo{
		Connected: true,
		DataDir:   cfg.DataDir,
		AdminAddr: cfg.AdminAddr,
	}
}

func (a *DesktopApp) client() (*client.Client, error) {
	a.mu.RLock()
	cli := a.cli
	lastErr := a.lastErr
	a.mu.RUnlock()
	if cli == nil {
		if lastErr != "" {
			return nil, errors.New(lastErr)
		}
		return nil, errors.New("not connected to orbixd daemon")
	}
	return cli, nil
}

func (a *DesktopApp) GetHealth() (contracts.HealthResponse, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.HealthResponse{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return cli.Health(ctx)
}

func (a *DesktopApp) GetSystemInfo() (contracts.SystemInfoResponse, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.SystemInfoResponse{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return cli.SystemInfo(ctx)
}

func (a *DesktopApp) ListRuntimes() (contracts.RuntimeListResponse, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.RuntimeListResponse{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return cli.ListRuntimes(ctx)
}

func (a *DesktopApp) ListApps() (contracts.ApplicationListResponse, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.ApplicationListResponse{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return cli.ListApps(ctx)
}

func (a *DesktopApp) GetApp(idOrName string) (contracts.ApplicationDTO, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.ApplicationDTO{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return cli.GetApp(ctx, idOrName)
}

func (a *DesktopApp) SelectDirectory(title string) (string, error) {
	if a.ctx == nil {
		return "", errors.New("desktop window not initialized")
	}
	if title == "" {
		title = "Select Application Folder"
	}
	return wailsRuntime.OpenDirectoryDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: title,
	})
}

func (a *DesktopApp) CreateApp(req contracts.CreateApplicationRequest) (contracts.ApplicationDTO, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.ApplicationDTO{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return cli.CreateApp(ctx, req)
}

func (a *DesktopApp) UpdateApp(idOrName string, req contracts.UpdateApplicationRequest) (contracts.ApplicationDTO, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.ApplicationDTO{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return cli.UpdateApp(ctx, idOrName, req)
}

func (a *DesktopApp) DeleteApp(idOrName string) error {
	cli, err := a.client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return cli.DeleteApp(ctx, idOrName)
}

func (a *DesktopApp) DeployApp(idOrName string) (contracts.DeploymentDTO, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.DeploymentDTO{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	return cli.Deploy(ctx, idOrName)
}

func (a *DesktopApp) ListDeployments(idOrName string, limit int) (contracts.DeploymentListResponse, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.DeploymentListResponse{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return cli.ListDeployments(ctx, idOrName, limit)
}

func (a *DesktopApp) RollbackApp(idOrName, targetDeploymentID string) (contracts.DeploymentDTO, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.DeploymentDTO{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	return cli.Rollback(ctx, idOrName, targetDeploymentID)
}

func (a *DesktopApp) CancelDeployment(deploymentID string) (contracts.DeploymentDTO, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.DeploymentDTO{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return cli.CancelDeployment(ctx, deploymentID)
}

func (a *DesktopApp) StartApp(idOrName string) (contracts.ProcessInstanceDTO, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.ProcessInstanceDTO{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return cli.StartApp(ctx, idOrName)
}

func (a *DesktopApp) StopApp(idOrName string) error {
	cli, err := a.client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return cli.StopApp(ctx, idOrName)
}

func (a *DesktopApp) RestartApp(idOrName string) (contracts.ProcessInstanceDTO, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.ProcessInstanceDTO{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return cli.RestartApp(ctx, idOrName)
}

func (a *DesktopApp) GetAppMetrics(idOrName string) (contracts.ProcessMetricsDTO, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.ProcessMetricsDTO{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return cli.AppMetrics(ctx, idOrName)
}

func (a *DesktopApp) ListEnv(idOrName string) (contracts.EnvVarListResponse, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.EnvVarListResponse{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return cli.ListEnv(ctx, idOrName)
}

func (a *DesktopApp) SetEnv(idOrName string, req contracts.SetEnvVarRequest) (contracts.EnvVarDTO, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.EnvVarDTO{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return cli.SetEnv(ctx, idOrName, req)
}

func (a *DesktopApp) DeleteEnv(idOrName, key string) error {
	cli, err := a.client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return cli.DeleteEnv(ctx, idOrName, key)
}

func (a *DesktopApp) GetAppGitTokenStatus(idOrName string) (contracts.GitTokenStatusResponse, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.GitTokenStatusResponse{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return cli.GetAppGitTokenStatus(ctx, idOrName)
}

func (a *DesktopApp) SetAppGitToken(idOrName, token string) (contracts.GitTokenStatusResponse, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.GitTokenStatusResponse{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return cli.SetAppGitToken(ctx, idOrName, token)
}

func (a *DesktopApp) DeleteAppGitToken(idOrName string) error {
	cli, err := a.client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return cli.DeleteAppGitToken(ctx, idOrName)
}

func (a *DesktopApp) ListDomains(appFilter string) (contracts.DomainListResponse, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.DomainListResponse{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return cli.ListDomains(ctx, appFilter)
}

func (a *DesktopApp) AddDomain(req contracts.AddDomainRequest) (contracts.DomainDTO, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.DomainDTO{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	return cli.AddDomain(ctx, req)
}

func (a *DesktopApp) RemoveDomain(hostname string) error {
	cli, err := a.client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return cli.RemoveDomain(ctx, hostname)
}

func (a *DesktopApp) GetTunnelStatus() (contracts.TunnelStatusDTO, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.TunnelStatusDTO{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return cli.TunnelStatus(ctx)
}

func (a *DesktopApp) SetupTunnel(req contracts.TunnelSetupRequest) (contracts.TunnelStatusDTO, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.TunnelStatusDTO{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	return cli.SetupTunnel(ctx, req)
}

func (a *DesktopApp) GetGoDaddyStatus() (contracts.GoDaddyStatusDTO, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.GoDaddyStatusDTO{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return cli.GoDaddyStatus(ctx)
}

func (a *DesktopApp) SetupGoDaddy(req contracts.GoDaddySetupRequest) (contracts.GoDaddyStatusDTO, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.GoDaddyStatusDTO{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return cli.SetupGoDaddy(ctx, req)
}

func (a *DesktopApp) GetProxyStatus() (contracts.ProxyStatusDTO, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.ProxyStatusDTO{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return cli.ProxyStatus(ctx)
}

func (a *DesktopApp) SetupNginx(req contracts.NginxSetupRequest) (contracts.NginxStatusDTO, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.NginxStatusDTO{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	return cli.SetupNginx(ctx, req)
}

func (a *DesktopApp) GetWebhookStatus(idOrName string) (contracts.WebhookStatusResponse, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.WebhookStatusResponse{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return cli.WebhookStatus(ctx, idOrName)
}

func (a *DesktopApp) ConfigureWebhook(idOrName string, req contracts.ConfigureWebhookRequest) (contracts.ConfigureWebhookResponse, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.ConfigureWebhookResponse{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return cli.ConfigureWebhook(ctx, idOrName, req)
}

func (a *DesktopApp) SetWebhookWatchPaths(idOrName string, req contracts.SetWebhookWatchPathsRequest) (contracts.WebhookWatchPathsResponse, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.WebhookWatchPathsResponse{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return cli.SetWebhookWatchPaths(ctx, idOrName, req)
}

func (a *DesktopApp) TailLogs(idOrName string, tail int) (contracts.LogTailResponse, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.LogTailResponse{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return cli.TailLogs(ctx, idOrName, tail)
}

func (a *DesktopApp) SetAgentLogAccess(idOrName string, enabled bool) (contracts.ApplicationDTO, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.ApplicationDTO{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return cli.SetAgentLogAccess(ctx, idOrName, enabled)
}

func (a *DesktopApp) ListAgentTokens() (contracts.AgentTokenListResponse, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.AgentTokenListResponse{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return cli.ListAgentTokens(ctx)
}

func (a *DesktopApp) CreateAgentToken(req contracts.CreateAgentTokenRequest) (contracts.CreateAgentTokenResponse, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.CreateAgentTokenResponse{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return cli.CreateAgentToken(ctx, req)
}

func (a *DesktopApp) RevokeAgentToken(tokenID string) error {
	cli, err := a.client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return cli.RevokeAgentToken(ctx, tokenID)
}

func (a *DesktopApp) ListAgentSessions() (contracts.AgentSessionListResponse, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.AgentSessionListResponse{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return cli.ListAgentSessions(ctx)
}

func (a *DesktopApp) DisconnectAgentSession(sessionID string) error {
	cli, err := a.client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return cli.DisconnectAgentSession(ctx, sessionID)
}

// StartLogStream opens a live SSE log stream from orbixd and emits "orbix:log" Wails events.
func (a *DesktopApp) StartLogStream(idOrName string, tail int) error {
	cli, err := a.client()
	if err != nil {
		return err
	}
	a.StopLogStream()

	ctx, cancel := context.WithCancel(context.Background())
	a.streamMu.Lock()
	a.streamCancel = cancel
	cb := a.onLogEvent
	a.streamMu.Unlock()

	go func() {
		_ = cli.StreamLogs(ctx, idOrName, tail, func(entry contracts.LogEntryDTO) {
			if cb != nil {
				cb(entry)
			}
		})
	}()
	return nil
}

func (a *DesktopApp) StopLogStream() {
	a.streamMu.Lock()
	cancel := a.streamCancel
	a.streamCancel = nil
	a.streamMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *DesktopApp) GetDesktopBuildInfo() DesktopBuildInfo {
	return currentDesktopBuildInfo()
}

func (a *DesktopApp) GetUpdateStatus() (contracts.UpdateStatusDTO, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.UpdateStatusDTO{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return cli.UpdateStatus(ctx)
}

func (a *DesktopApp) CheckForUpdates() (contracts.UpdateStatusDTO, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.UpdateStatusDTO{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	return cli.CheckForUpdates(ctx)
}

func (a *DesktopApp) UpdateSelfUpdateConfig(req contracts.UpdateConfigRequest) (contracts.UpdateStatusDTO, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.UpdateStatusDTO{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return cli.UpdateSelfUpdateConfig(ctx, req)
}

func (a *DesktopApp) ApplyUpdate(req contracts.ApplyUpdateRequest) (contracts.UpdateApplyResponse, error) {
	cli, err := a.client()
	if err != nil {
		return contracts.UpdateApplyResponse{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	res, err := cli.ApplyUpdate(ctx, req)
	if err != nil {
		return contracts.UpdateApplyResponse{}, err
	}
	if !req.StageOnly && res.Status.StagedDir != "" {
		if synced, serr := syncDesktopBinaryFromStage(res.Status.StagedDir, res.InstalledDir); serr == nil && synced {
			res.ReplacedFiles = append(res.ReplacedFiles, "orbix-desktop.exe")
		}
	}
	return res, nil
}

func (a *DesktopApp) RestartDesktop() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	if err := scheduleDesktopRelaunch(exe); err != nil {
		return err
	}
	if a.ctx != nil {
		wailsRuntime.Quit(a.ctx)
	}
	return nil
}
