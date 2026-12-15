//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

func scheduleDesktopRelaunch(exePath string) error {
	cmd := exec.Command("sh", "-c", `sleep 1 && exec "$1"`, "_", exePath)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}
