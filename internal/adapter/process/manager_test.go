package process_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	gproc "github.com/shirou/gopsutil/v4/process"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/process"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

func TestProcessManagerKillsEntireProcessTree(t *testing.T) {
	t.Parallel()
	uvPath, err := exec.LookPath("uv")
	if err != nil {
		t.Skip("uv not available for spawning portable python test tree")
	}

	ctx := context.Background()
	dir := t.TempDir()

	// Create a venv with python so we have a real portable interpreter on Windows & Linux.
	venvDir := filepath.Join(dir, ".venv")
	if out, err := exec.Command(uvPath, "venv", venvDir).CombinedOutput(); err != nil {
		t.Fatalf("create test venv: %v\n%s", err, string(out))
	}

	pyBin := filepath.Join(venvDir, "bin", "python")
	if _, err := os.Stat(pyBin); err != nil {
		pyBin = filepath.Join(venvDir, "Scripts", "python.exe")
	}

	// Parent script spawns a sleeping grandchild and writes the grandchild PID to a file.
	grandchildPIDFile := filepath.Join(dir, "grandchild.pid")
	script := `
import subprocess, sys, time
child = subprocess.Popen([sys.executable, "-c", "import time; time.sleep(60)"])
with open(sys.argv[1], "w") as f:
    f.write(str(child.pid))
print("parent_ready", flush=True)
time.sleep(60)
`
	scriptPath := filepath.Join(dir, "spawn_tree.py")
	if err := os.WriteFile(scriptPath, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}

	logMgr := logs.NewManager(filepath.Join(dir, "logs"), 0, 0)
	procMgr := process.NewManager(logMgr, slog.New(slog.NewTextHandler(io.Discard, nil)))

	inst, err := procMgr.Start(ctx, process.StartRequest{
		AppID:         "tree-app",
		DeploymentID:  "dep-1",
		Port:          18999,
		RestartPolicy: core.RestartNever,
		Spec: core.LaunchSpec{
			Command: pyBin,
			Args:    []string{scriptPath, grandchildPIDFile},
			WorkDir: dir,
		},
	})
	if err != nil {
		t.Fatalf("start process tree: %v", err)
	}
	procMgr.Promote("tree-app", inst.ID)

	// Wait until grandchild PID file is written.
	var grandchildPID int
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(grandchildPIDFile)
		if err == nil && strings.TrimSpace(string(raw)) != "" {
			grandchildPID, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
			if grandchildPID > 0 {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if grandchildPID == 0 {
		t.Fatal("grandchild process never wrote its PID")
	}

	// Verify metrics read live PID.
	metrics, ok := procMgr.Metrics(ctx, "tree-app")
	if !ok || metrics.PID != inst.PID {
		t.Fatalf("expected live metrics for pid %d, got %+v ok=%v", inst.PID, metrics, ok)
	}

	// Stop the supervised process and verify BOTH parent and grandchild are terminated!
	if err := procMgr.StopApp(ctx, "tree-app", 500*time.Millisecond); err != nil {
		t.Fatalf("stop app: %v", err)
	}

	// Poll briefly for OS cleanup of grandchild PID.
	alive := true
	checkUntil := time.Now().Add(3 * time.Second)
	for time.Now().Before(checkUntil) {
		exists, err := gproc.PidExistsWithContext(ctx, int32(grandchildPID))
		if err != nil || !exists {
			alive = false
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if alive {
		t.Fatalf("PROCESS LEAK: grandchild PID %d survived StopApp", grandchildPID)
	}
}
