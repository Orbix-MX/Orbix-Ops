//go:build !windows

package process

import (
	"os/exec"
	"syscall"
	"time"
)

type osHandle struct {
	pgid int
}

func configureProcessTree(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}
}

func attachProcessTree(cmd *exec.Cmd) (*osHandle, error) {
	return &osHandle{pgid: cmd.Process.Pid}, nil
}

func terminateProcessTree(cmd *exec.Cmd, h *osHandle, done <-chan struct{}, grace time.Duration) {
	pgid := 0
	if h != nil {
		pgid = h.pgid
	} else if cmd != nil && cmd.Process != nil {
		pgid = cmd.Process.Pid
	}

	if pgid > 0 {
		_ = syscall.Kill(-pgid, syscall.SIGTERM)
	}

	select {
	case <-done:
		return
	case <-time.After(grace):
	}

	if pgid > 0 {
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
	} else if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}

	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}

func cleanupOSHandle(_ *osHandle) {}
