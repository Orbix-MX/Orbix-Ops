//go:build windows

package updater

import (
	"fmt"
	"os/exec"
	"syscall"

	"github.com/orbix-deploy/orbix-deploy/internal/platform"
)

func isManagedService() bool {
	return platform.IsWindowsService()
}

// scheduleDaemonRestart triggers a detached Windows SCM restart after a short delay so the
// Admin API HTTP response can flush cleanly before orbixd stops and restarts with the new binary.
func scheduleDaemonRestart() error {
	if !platform.IsWindowsService() {
		return fmt.Errorf("orbixd is running in foreground mode; restart manually")
	}
	script := fmt.Sprintf(
		`Start-Sleep -Seconds 2; Restart-Service -Name '%s' -Force`,
		platform.ServiceName,
	)
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | 0x08000000, // CREATE_NO_WINDOW
	}
	return cmd.Start()
}

// ScheduleExecutableRelaunch spawns a detached helper that waits briefly and starts exePath again.
// Used by orbix-desktop to seamlessly relaunch into the newly installed binary.
func ScheduleExecutableRelaunch(exePath string) error {
	escaped := escapePowerShellSingleQuoted(exePath)
	script := fmt.Sprintf(`Start-Sleep -Milliseconds 900; Start-Process -FilePath '%s'`, escaped)
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | 0x08000000, // CREATE_NO_WINDOW
	}
	return cmd.Start()
}

func escapePowerShellSingleQuoted(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if r == '\'' {
			out = append(out, '\'', '\'')
		} else {
			out = append(out, r)
		}
	}
	return string(out)
}
