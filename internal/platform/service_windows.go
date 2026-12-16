//go:build windows

package platform

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	ServiceName        = "OrbixDeploy"
	ServiceDisplayName = "Orbix Deploy Daemon"
	ServiceDescription = "Self-hosted PaaS daemon managing native Python & Go applications, AI agents, Caddy reverse proxy, and Cloudflare Tunnel."
)

// IsWindowsService reports whether the process was launched by Windows Service Control Manager.
func IsWindowsService() bool {
	ok, err := svc.IsWindowsService()
	return err == nil && ok
}

// DefaultServiceDataDir returns C:\ProgramData\OrbixDeploy for Windows Service deployments.
func DefaultServiceDataDir() string {
	if pd := os.Getenv("ProgramData"); pd != "" {
		return filepath.Join(pd, "OrbixDeploy")
	}
	return `C:\ProgramData\OrbixDeploy`
}

type windowsServiceHandler struct {
	run func(ctx context.Context) error
}

func (h *windowsServiceHandler) Execute(_ []string, r <-chan svc.ChangeRequest, s chan<- svc.Status) (bool, uint32) {
	const accepted = svc.AcceptStop | svc.AcceptShutdown
	s <- svc.Status{State: svc.StartPending}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- h.run(ctx)
	}()

	s <- svc.Status{State: svc.Running, Accepts: accepted}

	for {
		select {
		case err := <-errCh:
			s <- svc.Status{State: svc.StopPending}
			if err != nil {
				return false, 1
			}
			return false, 0
		case req := <-r:
			switch req.Cmd {
			case svc.Interrogate:
				s <- req.CurrentStatus
			case svc.Stop, svc.Shutdown:
				s <- svc.Status{State: svc.StopPending}
				cancel()
				select {
				case <-errCh:
				case <-time.After(18 * time.Second):
				}
				return false, 0
			}
		}
	}
}

// RunAsService hands execution over to the Windows Service Control Manager.
func RunAsService(run func(ctx context.Context) error) error {
	return svc.Run(ServiceName, &windowsServiceHandler{run: run})
}

// InstallService registers orbixd as an auto-starting Windows Service with automatic crash recovery.
func InstallService(exePath, dataDir, adminAddr string) error {
	absExe, err := filepath.Abs(exePath)
	if err != nil {
		return err
	}
	if dataDir == "" {
		dataDir = DefaultServiceDataDir()
	}

	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to Windows SCM (run as Administrator): %w", err)
	}
	defer m.Disconnect()

	args := []string{"serve", "--data-dir", dataDir}
	if adminAddr != "" {
		args = append(args, "--admin-addr", adminAddr)
	}

	if existing, err := m.OpenService(ServiceName); err == nil {
		defer existing.Close()
		cfg, cfgErr := existing.Config()
		if cfgErr == nil {
			cmdLine := fmt.Sprintf(`"%s" serve --data-dir "%s"`, absExe, dataDir)
			if adminAddr != "" {
				cmdLine += fmt.Sprintf(` --admin-addr "%s"`, adminAddr)
			}
			cfg.BinaryPathName = cmdLine
			cfg.DisplayName = ServiceDisplayName
			cfg.Description = ServiceDescription
			cfg.StartType = mgr.StartAutomatic
			cfg.DelayedAutoStart = true
			_ = existing.UpdateConfig(cfg)
		}
		_ = existing.SetRecoveryActions([]mgr.RecoveryAction{
			{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
			{Type: mgr.ServiceRestart, Delay: 15 * time.Second},
			{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
		}, 86400)
		return nil
	}

	s, err := m.CreateService(ServiceName, absExe, mgr.Config{
		DisplayName:      ServiceDisplayName,
		Description:      ServiceDescription,
		StartType:        mgr.StartAutomatic,
		DelayedAutoStart: true,
	}, args...)
	if err != nil {
		return fmt.Errorf("create Windows Service %q: %w", ServiceName, err)
	}
	defer s.Close()

	// Configure SCM auto-recovery on unexpected failure (restart after 5s, 15s, 30s).
	_ = s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 15 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
	}, 86400)

	return nil
}

func UninstallService() error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to Windows SCM (run as Administrator): %w", err)
	}
	defer m.Disconnect()

	s, err := m.OpenService(ServiceName)
	if err != nil {
		return fmt.Errorf("service %q is not installed: %w", ServiceName, err)
	}
	defer s.Close()

	_, _ = s.Control(svc.Stop)
	time.Sleep(1 * time.Second)
	return s.Delete()
}

func StartService() error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to Windows SCM (run as Administrator): %w", err)
	}
	defer m.Disconnect()

	s, err := m.OpenService(ServiceName)
	if err != nil {
		return err
	}
	defer s.Close()
	return s.Start()
}

func StopService() error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to Windows SCM (run as Administrator): %w", err)
	}
	defer m.Disconnect()

	s, err := m.OpenService(ServiceName)
	if err != nil {
		return err
	}
	defer s.Close()

	st, err := s.Control(svc.Stop)
	if err != nil {
		return err
	}
	deadline := time.Now().Add(15 * time.Second)
	for st.State != svc.Stopped && time.Now().Before(deadline) {
		time.Sleep(300 * time.Millisecond)
		st, err = s.Query()
		if err != nil {
			break
		}
	}
	return nil
}

func QueryServiceStatus() (string, error) {
	m, err := mgr.Connect()
	if err != nil {
		return "", err
	}
	defer m.Disconnect()

	s, err := m.OpenService(ServiceName)
	if err != nil {
		return "not_installed", nil
	}
	defer s.Close()

	st, err := s.Query()
	if err != nil {
		return "", err
	}
	switch st.State {
	case svc.Running:
		return "running", nil
	case svc.Stopped:
		return "stopped", nil
	case svc.StartPending:
		return "starting", nil
	case svc.StopPending:
		return "stopping", nil
	default:
		return fmt.Sprintf("state(%d)", st.State), nil
	}
}
