//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"strings"
	"syscall"
)

func scheduleDesktopRelaunch(exePath string) error {
	escaped := strings.ReplaceAll(exePath, "'", "''")
	script := fmt.Sprintf(`Start-Sleep -Milliseconds 900; Start-Process -FilePath '%s'`, escaped)
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | 0x08000000, // CREATE_NO_WINDOW
	}
	return cmd.Start()
}
