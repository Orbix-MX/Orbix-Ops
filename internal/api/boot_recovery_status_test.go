package api_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/git"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/process"
	rt "github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime/golang"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/secrets"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite"
	"github.com/orbix-deploy/orbix-deploy/internal/api"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
	"github.com/orbix-deploy/orbix-deploy/pkg/client"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

type failingProxyUpdater struct{}

func (failingProxyUpdater) UpdateAppUpstream(_ context.Context, _ string, _ int) error {
	return errors.New("simulated caddy/network not ready during OS reboot")
}

func TestObservedStatusDriftAndBootRecoveryResilience(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	tmpDir := t.TempDir()
	localSrc := filepath.Join(tmpDir, "src-go-app")
	if err := os.MkdirAll(localSrc, 0o755); err != nil {
		t.Fatalf("mkdir src: %v", err)
	}
	if err := os.WriteFile(filepath.Join(localSrc, "go.mod"), []byte("module bootrec\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	mainGo := `package main
import (
	"fmt"
	"net/http"
	"os"
)
func main() {
	port := os.Getenv("PORT")
	if port == "" { port = "8080" }
	http.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "ok")
	})
	_ = http.ListenAndServe("127.0.0.1:"+port, nil)
}
`
	if err := os.WriteFile(filepath.Join(localSrc, "main.go"), []byte(mainGo), 0o644); err != nil {
		t.Fatalf("write main.go: %v", err)
	}

	dbPath := filepath.Join(tmpDir, "orbix.db")
	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	secretMgr, err := secrets.NewManager(tmpDir)
	if err != nil {
		t.Fatalf("secret manager: %v", err)
	}
	store := sqlite.NewStore(db)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	logMgr := logs.NewManager(filepath.Join(tmpDir, "logs"), 0, 0)

	// --- Boot #1: Deploy a real local Go app and verify observed status == running ---
	procMgr1 := process.NewManager(logMgr, logger)
	appSvc := service.NewApplicationService(store, store, logger)
	sysSvc := service.NewSystemService(store, tmpDir, "127.0.0.1:9090")
	envSvc := service.NewEnvService(appSvc, store, secretMgr, store, logger)
	deploySvc1 := service.NewDeploymentService(service.DeploymentServiceConfig{
		Apps:        appSvc,
		AppRepo:     store,
		EnvService:  envSvc,
		Repo:        store,
		GitClient:   git.NewClient(),
		Runtimes:    rt.NewRegistry(golang.NewEngine()),
		ProcManager: procMgr1,
		LogManager:  logMgr,
		Audit:       store,
		ReleasesDir: filepath.Join(tmpDir, "releases"),
		Logger:      logger,
	})

	const token = "boot-test-token"
	srv1 := httptest.NewServer(api.NewAdminServer(api.AdminServerDeps{
		AdminToken: token,
		Apps:       appSvc,
		System:     sysSvc,
		Env:        envSvc,
		Deploy:     deploySvc1,
		Logs:       logMgr,
		Logger:     logger,
	}).Handler())
	defer srv1.Close()

	cli1 := client.New(srv1.URL, token, client.WithClientName("boot-test"))
	created, err := cli1.CreateApp(ctx, contracts.CreateApplicationRequest{
		Name:        "boot-go-app",
		SourceType:  "local",
		LocalPath:   localSrc,
		RuntimeType: "go",
	})
	if err != nil {
		t.Fatalf("create app: %v", err)
	}
	if created.Status != "stopped" {
		t.Fatalf("expected newly created app status=stopped, got %q", created.Status)
	}

	dep, err := cli1.Deploy(ctx, created.Name)
	if err != nil || dep.Status != "succeeded" {
		t.Fatalf("deploy failed: %+v err=%v", dep, err)
	}

	listed, err := cli1.ListApps(ctx)
	if err != nil || listed.Total != 1 {
		t.Fatalf("list apps failed: %+v err=%v", listed, err)
	}
	if listed.Items[0].Status != "running" || listed.Items[0].PID == 0 || listed.Items[0].Port == 0 {
		t.Fatalf("expected live running status/pid/port in ListApps, got %+v", listed.Items[0])
	}

	// Simulate OS reboot: stop all processes in procMgr1 without changing desired_state in SQLite.
	procMgr1.ShutdownAll(context.Background())

	// --- Boot #2: Fresh daemon with empty ProcessManager + failing ProxyUpdater during boot ---
	procMgr2 := process.NewManager(logMgr, logger)
	defer procMgr2.ShutdownAll(context.Background())

	deploySvc2 := service.NewDeploymentService(service.DeploymentServiceConfig{
		Apps:        appSvc,
		AppRepo:     store,
		EnvService:  envSvc,
		Repo:        store,
		GitClient:   git.NewClient(),
		Runtimes:    rt.NewRegistry(golang.NewEngine()),
		ProcManager: procMgr2,
		LogManager:  logMgr,
		Proxy:       failingProxyUpdater{},
		Audit:       store,
		ReleasesDir: filepath.Join(tmpDir, "releases"),
		Logger:      logger,
	})
	srv2 := httptest.NewServer(api.NewAdminServer(api.AdminServerDeps{
		AdminToken: token,
		Apps:       appSvc,
		System:     sysSvc,
		Env:        envSvc,
		Deploy:     deploySvc2,
		Logs:       logMgr,
		Logger:     logger,
	}).Handler())
	defer srv2.Close()
	cli2 := client.New(srv2.URL, token, client.WithClientName("boot-test-2"))

	// Before recovery finishes, ListApps MUST report observed status="stopped" even though desired_state="running"!
	beforeRec, err := cli2.ListApps(ctx)
	if err != nil || beforeRec.Total != 1 {
		t.Fatalf("list apps before recovery: %+v err=%v", beforeRec, err)
	}
	if beforeRec.Items[0].DesiredState != "running" || beforeRec.Items[0].Status != "stopped" {
		t.Fatalf("expected desired_state=running and observed status=stopped before recovery, got desired=%q status=%q",
			beforeRec.Items[0].DesiredState, beforeRec.Items[0].Status)
	}

	// Run StartBootRecovery: app MUST come up running even though ProxyUpdater fails transiently!
	var onRecoveredCalls atomic.Int32
	deploySvc2.StartBootRecovery(ctx, func(_ context.Context) {
		onRecoveredCalls.Add(1)
	})

	deadline := time.Now().Add(30 * time.Second)
	var recoveredApp contracts.ApplicationDTO
	for time.Now().Before(deadline) {
		res, err := cli2.ListApps(ctx)
		if err == nil && res.Total == 1 && res.Items[0].Status == "running" {
			recoveredApp = res.Items[0]
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if recoveredApp.Status != "running" || recoveredApp.PID == 0 || recoveredApp.Port == 0 {
		t.Fatalf("expected app to recover to status=running despite failing proxy sync, got %+v", recoveredApp)
	}
	if onRecoveredCalls.Load() < 1 {
		t.Fatalf("expected onRecovered callback to run after boot recovery")
	}
}
