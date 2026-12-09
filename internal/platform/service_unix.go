//go:build !windows

package platform

import (
	"context"
	"errors"
	"os/exec"
	"strings"
)

const ServiceName = "orbixd"

func IsWindowsService() bool {
	return false
}

func DefaultServiceDataDir() string {
	return "/var/lib/orbix"
}

func RunAsService(run func(ctx context.Context) error) error {
	return run(context.Background())
}

func InstallService(_, _, _ string) error {
	return errors.New("on Linux, install the systemd unit using installers/linux/install.sh")
}

func UninstallService() error {
	return errors.New("on Linux, uninstall the systemd unit using installers/linux/uninstall.sh")
}

func StartService() error {
	return exec.Command("systemctl", "start", ServiceName).Run()
}

func StopService() error {
	return exec.Command("systemctl", "stop", ServiceName).Run()
}

func QueryServiceStatus() (string, error) {
	out, err := exec.Command("systemctl", "is-active", ServiceName).Output()
	if err != nil {
		return strings.TrimSpace(string(out)), nil
	}
	return strings.TrimSpace(string(out)), nil
}
