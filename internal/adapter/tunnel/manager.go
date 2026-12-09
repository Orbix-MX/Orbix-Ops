package tunnel

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/process"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/tools"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

const cloudflaredAppID = "_infra_cloudflared"

type LocalStatus struct {
	Running    bool
	PID        int
	Restarts   int
	BinaryPath string
}

// Manager supervises the local cloudflared tunnel connector using Process Manager
// and injects the tunnel token exclusively via TUNNEL_TOKEN env var (never argv).
type Manager struct {
	dataDir     string
	provisioner *tools.Provisioner
	procMgr     *process.Manager
	logMgr      *logs.Manager
	logger      *slog.Logger

	mu         sync.Mutex
	binaryPath string
}

func NewManager(dataDir string, provisioner *tools.Provisioner, procMgr *process.Manager, logMgr *logs.Manager, logger *slog.Logger) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	return &Manager{
		dataDir:     dataDir,
		provisioner: provisioner,
		procMgr:     procMgr,
		logMgr:      logMgr,
		logger:      logger,
	}
}

func (m *Manager) Start(ctx context.Context, tunnelToken string) error {
	if tunnelToken == "" {
		return fmt.Errorf("cloudflare tunnel token is required")
	}

	binPath, err := m.provisioner.Ensure(ctx, "cloudflared")
	if err != nil {
		return fmt.Errorf("provision cloudflared binary: %w", err)
	}

	// Register token in log redactor BEFORE starting cloudflared.
	if m.logMgr != nil {
		m.logMgr.RegisterSecrets(cloudflaredAppID, []string{tunnelToken})
	}

	_ = m.procMgr.StopApp(ctx, cloudflaredAppID, 3*time.Second)

	inst, err := m.procMgr.Start(ctx, process.StartRequest{
		AppID:         cloudflaredAppID,
		DeploymentID:  "cloudflared-runtime",
		Port:          0,
		RestartPolicy: core.RestartAlways,
		Spec: core.LaunchSpec{
			Command: binPath,
			Args:    []string{"tunnel", "--no-autoupdate", "run"},
			WorkDir: m.dataDir,
			Env: map[string]string{
				"TUNNEL_TOKEN": tunnelToken,
			},
		},
	})
	if err != nil {
		return fmt.Errorf("start cloudflared: %w", err)
	}
	m.procMgr.Promote(cloudflaredAppID, inst.ID)

	m.mu.Lock()
	m.binaryPath = binPath
	m.mu.Unlock()

	m.logger.Info("cloudflared tunnel process started", slog.Int("pid", inst.PID))
	return nil
}

func (m *Manager) Stop(ctx context.Context) error {
	return m.procMgr.StopApp(ctx, cloudflaredAppID, 3*time.Second)
}

func (m *Manager) Status() LocalStatus {
	m.mu.Lock()
	binPath := m.binaryPath
	m.mu.Unlock()

	if binPath == "" {
		if p, ok := m.provisioner.Resolve("cloudflared"); ok {
			binPath = p
		}
	}

	inst, ok := m.procMgr.ActiveInstance(cloudflaredAppID)
	if !ok {
		return LocalStatus{Running: false, BinaryPath: binPath}
	}
	return LocalStatus{
		Running:    inst.Status == core.ProcessRunning,
		PID:        inst.PID,
		Restarts:   inst.RestartCount,
		BinaryPath: binPath,
	}
}
