package node

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	rt "github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime/golang"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

func TestScriptsAndOverrides(t *testing.T) {
	e := NewEngine()
	req := rt.BuildRequest{WorkDir: t.TempDir(), Port: 4321, Env: map[string]string{"PORT": "1"}}
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(req.WorkDir, name), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, data := range []string{"null", "{", "{}", `{"scripts":{"start":42}}`} {
		write("package.json", data)
		if err := e.InstallDependencies(context.Background(), req, nil); err == nil {
			t.Fatalf("accepted %s", data)
		}
	}
	write("package.json", "{}")
	req.App.StartCmd = "node server.js $PORT"
	if err := e.Build(context.Background(), req, nil); err != nil {
		t.Fatal(err)
	}
	spec, err := e.ResolveLaunchSpec(req)
	if err != nil || spec.Env["PORT"] != "4321" || req.Env["PORT"] != "1" || spec.Args[len(spec.Args)-1] != "node server.js 4321" {
		t.Fatalf("override: %+v %v", spec, err)
	}
	reg := rt.NewRegistry(golang.NewEngine(), e)
	got, err := reg.Resolve(core.RuntimeAuto, req.WorkDir)
	if err != nil || got != e {
		t.Fatal("expected node")
	}
	write("go.mod", "module example")
	got, err = reg.Resolve(core.RuntimeAuto, req.WorkDir)
	if err != nil || got.Type() != core.RuntimeGo {
		t.Fatal("Go priority changed")
	}
}

func TestOfflineInstallAndLockfileFailure(t *testing.T) {
	if _, err := exec.LookPath("npm"); err != nil {
		t.Skip("npm unavailable")
	}
	t.Setenv("npm_config_offline", "true")
	req := rt.BuildRequest{WorkDir: t.TempDir()}
	e := NewEngine()
	var log bytes.Buffer
	pkg := filepath.Join(req.WorkDir, "package.json")
	if err := os.WriteFile(pkg, []byte(`{"name":"test-app","version":"1.0.0","scripts":{"start":"node server.js"}}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := e.InstallDependencies(context.Background(), req, &log); err != nil || !strings.Contains(log.String(), "npm install ") {
		t.Fatalf("install: %v %s", err, log.String())
	}
	if err := os.WriteFile(filepath.Join(req.WorkDir, "package-lock.json"), []byte("{"), 0644); err != nil {
		t.Fatal(err)
	}
	log.Reset()
	if err := e.InstallDependencies(context.Background(), req, &log); err == nil || !strings.Contains(log.String(), "npm ci ") || strings.Contains(log.String(), "[runtime:node] npm install ") {
		t.Fatalf("expected ci failure: %v %s", err, log.String())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req.App.BuildCmd = "exit 1"
	if err := e.Build(ctx, req, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}
