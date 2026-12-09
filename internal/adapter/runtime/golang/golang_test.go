package golang_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	rt "github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime/golang"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

func TestGoRuntimeDetectBuildAndLaunchSpec(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	workDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(workDir, "go.mod"), []byte("module example.com/testagent\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "main.go"), []byte("package main\nimport \"fmt\"\nfunc main() { fmt.Println(\"ok\") }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	eng := golang.NewEngine()
	if !eng.Detect(workDir) {
		t.Fatal("expected go runtime to be detected")
	}
	if err := eng.ValidateHost(ctx); err != nil {
		t.Fatalf("validate host: %v", err)
	}

	req := rt.BuildRequest{
		App: core.Application{
			Name:        "go-test",
			RuntimeType: core.RuntimeGo,
		},
		ReleaseDir: workDir,
		WorkDir:    workDir,
		Port:       18456,
		Env:        map[string]string{"APP_VERSION": "1.0.0"},
	}

	var logBuf bytes.Buffer
	if err := eng.InstallDependencies(ctx, req, &logBuf); err != nil {
		t.Fatalf("install deps failed: %v\n%s", err, logBuf.String())
	}
	if err := eng.Build(ctx, req, &logBuf); err != nil {
		t.Fatalf("build failed: %v\n%s", err, logBuf.String())
	}

	spec, err := eng.ResolveLaunchSpec(req)
	if err != nil {
		t.Fatalf("resolve launch spec: %v", err)
	}
	if _, err := os.Stat(spec.Command); err != nil {
		t.Fatalf("expected compiled binary at %q: %v", spec.Command, err)
	}
	if spec.Env["PORT"] != "18456" || spec.Env["APP_VERSION"] != "1.0.0" {
		t.Fatalf("unexpected launch spec env: %+v", spec.Env)
	}
}
