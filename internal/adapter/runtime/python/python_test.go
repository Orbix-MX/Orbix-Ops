package python_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	rt "github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime/python"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

func TestPythonRuntimeDetectInstallAndLaunchSpec(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("uv"); err != nil {
		t.Skip("uv not installed in PATH")
	}

	ctx := context.Background()
	workDir := t.TempDir()

	// Create a real minimal Python app with empty requirements.txt + main.py.
	if err := os.WriteFile(filepath.Join(workDir, "requirements.txt"), []byte("# no external deps\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "main.py"), []byte("print('ready')\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	eng := python.NewEngine("")
	if !eng.Detect(workDir) {
		t.Fatal("expected python runtime to be detected")
	}
	if err := eng.ValidateHost(ctx); err != nil {
		t.Fatalf("validate host: %v", err)
	}

	req := rt.BuildRequest{
		App: core.Application{
			Name:        "py-test",
			RuntimeType: core.RuntimePython,
			StartCmd:    "python main.py --port ${PORT}",
		},
		ReleaseDir: workDir,
		WorkDir:    workDir,
		Port:       18123,
		Env:        map[string]string{"APP_ENV": "test"},
	}

	var logBuf bytes.Buffer
	if err := eng.InstallDependencies(ctx, req, &logBuf); err != nil {
		t.Fatalf("install deps failed: %v\nlogs:\n%s", err, logBuf.String())
	}

	spec, err := eng.ResolveLaunchSpec(req)
	if err != nil {
		t.Fatalf("resolve launch spec: %v", err)
	}
	if !strings.Contains(spec.Command, ".venv") {
		t.Fatalf("expected venv python binary, got %q", spec.Command)
	}
	if spec.Env["PORT"] != "18123" || spec.Env["APP_ENV"] != "test" {
		t.Fatalf("unexpected spec env: %+v", spec.Env)
	}
	if len(spec.Args) != 3 || spec.Args[2] != "18123" {
		t.Fatalf("expected expanded ${PORT} in args, got %v", spec.Args)
	}
}
