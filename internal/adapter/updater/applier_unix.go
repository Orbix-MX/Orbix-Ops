//go:build !windows

package updater

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"github.com/orbix-deploy/orbix-deploy/internal/platform"
)

func isManagedService() bool {
	return os.Getenv("INVOCATION_ID") != ""
}

func scheduleDaemonRestart() error {
	if !isManagedService() {
		return fmt.Errorf("orbixd is running in foreground mode; restart manually")
	}
	cmd := exec.Command("sh", "-c", fmt.Sprintf("sleep 2 && systemctl restart %s", platform.ServiceName))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

func ScheduleExecutableRelaunch(exePath string) error {
	cmd := exec.Command("sh", "-c", `sleep 1 && exec "$1"`, "_", exePath)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}
