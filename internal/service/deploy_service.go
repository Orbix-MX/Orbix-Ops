package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/git"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/process"
	rt "github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/source"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

type DeploymentRepository interface {
	NextDeploymentSequence(ctx context.Context, appID string) (int64, error)
	CreateDeployment(ctx context.Context, d core.Deployment) (core.Deployment, error)
	GetDeploymentByID(ctx context.Context, id string) (core.Deployment, error)
	ListDeploymentsByApp(ctx context.Context, appID string, limit int64) ([]core.Deployment, error)
	UpdateDeployment(ctx context.Context, d core.Deployment) (core.Deployment, error)
	CreateProcessInstance(ctx context.Context, p core.ProcessInstance) (core.ProcessInstance, error)
	UpdateProcessInstance(ctx context.Context, p core.ProcessInstance) (core.ProcessInstance, error)
	GetLatestProcessInstanceByApp(ctx context.Context, appID string) (core.ProcessInstance, error)
	FailInFlightOnBoot(ctx context.Context, reason string, now time.Time) (int64, int64, error)
}

// ProxyUpdater is implemented in Phase 3 by Caddy Reverse Proxy Manager.
type ProxyUpdater interface {
	UpdateAppUpstream(ctx context.Context, appID string, port int) error
}

type DeploymentService struct {
	apps        *ApplicationService
	appRepo     AppRepository
	envSvc      *EnvService
	repo        DeploymentRepository
	gitClient   *git.Client
	runtimes    *rt.Registry
	procMgr     *process.Manager
	logMgr      *logs.Manager
	ports       *PortAllocator
	proxy       ProxyUpdater
	audit       AuditRecorder
	releasesDir string
	logger      *slog.Logger

	locksMu   sync.Mutex
	appLocks  map[string]bool
	cancelsMu sync.Mutex
	cancels   map[string]context.CancelFunc
}

type DeploymentServiceConfig struct {
	Apps        *ApplicationService
	AppRepo     AppRepository
	EnvService  *EnvService
	Repo        DeploymentRepository
	GitClient   *git.Client
	Runtimes    *rt.Registry
	ProcManager *process.Manager
	LogManager  *logs.Manager
	Ports       *PortAllocator
	Proxy       ProxyUpdater
	Audit       AuditRecorder
	ReleasesDir string
	Logger      *slog.Logger
}

func NewDeploymentService(cfg DeploymentServiceConfig) *DeploymentService {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	ports := cfg.Ports
	if ports == nil {
		ports = NewPortAllocator(0, 0)
	}
	return &DeploymentService{
		apps:        cfg.Apps,
		appRepo:     cfg.AppRepo,
		envSvc:      cfg.EnvService,
		repo:        cfg.Repo,
		gitClient:   cfg.GitClient,
		runtimes:    cfg.Runtimes,
		procMgr:     cfg.ProcManager,
		logMgr:      cfg.LogManager,
		ports:       ports,
		proxy:       cfg.Proxy,
		audit:       cfg.Audit,
		releasesDir: cfg.ReleasesDir,
		logger:      logger,
		appLocks:    make(map[string]bool),
		cancels:     make(map[string]context.CancelFunc),
	}
}

func (s *DeploymentService) acquireAppLock(appID string) bool {
	s.locksMu.Lock()
	defer s.locksMu.Unlock()
	if s.appLocks[appID] {
		return false
	}
	s.appLocks[appID] = true
	return true
}

func (s *DeploymentService) releaseAppLock(appID string) {
	s.locksMu.Lock()
	delete(s.appLocks, appID)
	s.locksMu.Unlock()
}

// Deploy executes a full immutable release deployment for appIDOrName.
func (s *DeploymentService) Deploy(ctx context.Context, actor, appIDOrName string, trigger core.TriggerType) (core.Deployment, error) {
	app, err := s.apps.Get(ctx, appIDOrName)
	if err != nil {
		return core.Deployment{}, err
	}
	if issues := s.apps.ValidateForDeploy(app); len(issues) > 0 {
		return core.Deployment{}, core.NewValidationError(
			issues[0].Field,
			fmt.Sprintf("cannot deploy %q until all configuration is valid: %s", app.Name, issues[0].Message),
		)
	}
	if !s.acquireAppLock(app.ID) {
		return core.Deployment{}, fmt.Errorf("%w: another deployment is already in progress for %q", core.ErrConflict, app.Name)
	}
	defer s.releaseAppLock(app.ID)

	if trigger == "" {
		trigger = core.TriggerManual
	}
	seq, err := s.repo.NextDeploymentSequence(ctx, app.ID)
	if err != nil {
		return core.Deployment{}, err
	}

	depID := uuid.NewString()
	releaseDir := filepath.Join(s.releasesDir, app.ID, fmt.Sprintf("r%04d-%s", seq, depID[:8]))
	logPath := s.logMgr.DeploymentLogPath(depID)

	dep := core.Deployment{
		ID:          depID,
		AppID:       app.ID,
		SequenceNum: seq,
		TriggerType: trigger,
		Status:      core.DeploymentQueued,
		ReleaseDir:  releaseDir,
		LogPath:     logPath,
		CreatedAt:   time.Now().UTC(),
	}
	dep, err = s.repo.CreateDeployment(ctx, dep)
	if err != nil {
		return core.Deployment{}, err
	}

	deployCtx, cancelDeploy := context.WithCancel(ctx)
	s.registerCancel(dep.ID, cancelDeploy)
	defer s.clearCancel(dep.ID)
	ctx = deployCtx

	logWriter := s.logMgr.NewStreamWriter(app.ID, "deploy", logPath)
	defer logWriter.Close()

	failDeploy := func(stageErr error) (core.Deployment, error) {
		targetStatus := core.DeploymentFailed
		if errors.Is(stageErr, context.Canceled) {
			targetStatus = core.DeploymentCancelled
		}
		fmt.Fprintf(logWriter, "[deploy] %s: %v\n", strings.ToUpper(string(targetStatus)), stageErr)
		dep.ErrorMessage = stageErr.Error()
		_ = dep.TransitionTo(targetStatus, time.Now().UTC())
		updated, uerr := s.repo.UpdateDeployment(context.Background(), dep)
		if uerr == nil {
			dep = updated
		}
		s.recordAudit(context.Background(), actor, "deployment."+string(targetStatus), dep.ID, core.AuditFailure, map[string]any{
			"app":   app.Name,
			"error": stageErr.Error(),
		})
		return dep, stageErr
	}

	transition := func(next core.DeploymentStatus) error {
		if err := dep.TransitionTo(next, time.Now().UTC()); err != nil {
			return err
		}
		updated, err := s.repo.UpdateDeployment(ctx, dep)
		if err != nil {
			return err
		}
		dep = updated
		fmt.Fprintf(logWriter, "[deploy] stage -> %s\n", next)
		return nil
	}

	// Stage: Preparing (load env + secrets, register secret redactor BEFORE acquiring source/build!)
	if err := transition(core.DeploymentPreparing); err != nil {
		return failDeploy(err)
	}
	envMap, secretVals, err := s.envSvc.ResolveForProcess(ctx, app.ID)
	if err != nil {
		return failDeploy(fmt.Errorf("resolve app environment: %w", err))
	}
	var gitToken string
	if !app.IsLocalSource() {
		gitToken = s.envSvc.ResolveGitToken(ctx, app.ID)
		if gitToken != "" {
			secretVals = append(secretVals, gitToken)
		}
	}
	s.logMgr.RegisterSecrets(app.ID, secretVals)

	if app.IsLocalSource() {
		// Local folder deployment: copy an immutable snapshot directly into releaseDir,
		// skipping Git/GitHub/Azure cloning and credentials altogether.
		snap, err := source.CopyLocalDir(ctx, source.CopyRequest{
			SkipNodeModules: s.isLocalNodeApp(app),
			SourceDir:       app.LocalPath,
			DestDir:         releaseDir,
			LogWriter:       logWriter,
		})
		if err != nil {
			_ = os.RemoveAll(releaseDir)
			return failDeploy(err)
		}
		dep.CommitSHA = snap.Fingerprint
		dep.CommitMessage = snap.Summary
		dep, _ = s.repo.UpdateDeployment(ctx, dep)
		fmt.Fprintf(logWriter, "[deploy] prepared local snapshot %s (%s)\n", snap.Fingerprint, snap.Summary)
	} else {
		// Stage: Cloning
		if err := transition(core.DeploymentCloning); err != nil {
			return failDeploy(err)
		}
		commit, err := s.gitClient.Clone(ctx, git.CloneRequest{
			RepoURL:   app.RepoURL,
			Branch:    app.Branch,
			DestDir:   releaseDir,
			Token:     gitToken,
			LogWriter: logWriter,
		})
		if err != nil {
			_ = os.RemoveAll(releaseDir)
			return failDeploy(err)
		}
		dep.CommitSHA = commit.SHA
		dep.CommitMessage = commit.Message
		dep, _ = s.repo.UpdateDeployment(ctx, dep)
		fmt.Fprintf(logWriter, "[deploy] checked out commit %s (%s)\n", shortSHA(commit.SHA), commit.Message)
	}

	workDir, err := safeResolveWorkDir(releaseDir, app.WorkingDir)
	if err != nil {
		_ = os.RemoveAll(releaseDir)
		return failDeploy(err)
	}

	// Optional declarative orbix.yaml support (admin settings always take precedence).
	if mergedApp, merr := applyReleaseManifest(workDir, app, envMap, true); merr != nil {
		_ = os.RemoveAll(releaseDir)
		return failDeploy(merr)
	} else {
		app = mergedApp
	}

	engine, err := s.runtimes.Resolve(app.RuntimeType, workDir)
	if err != nil {
		_ = os.RemoveAll(releaseDir)
		return failDeploy(err)
	}
	if err := engine.ValidateHost(ctx); err != nil {
		_ = os.RemoveAll(releaseDir)
		return failDeploy(err)
	}
	fmt.Fprintf(logWriter, "[deploy] runtime selected: %s\n", engine.Type())

	// Stage: Installing
	if err := transition(core.DeploymentInstalling); err != nil {
		return failDeploy(err)
	}
	buildReq := rt.BuildRequest{
		App:        app,
		ReleaseDir: releaseDir,
		WorkDir:    workDir,
		Env:        envMap,
	}
	if err := engine.InstallDependencies(ctx, buildReq, logWriter); err != nil {
		_ = os.RemoveAll(releaseDir)
		return failDeploy(err)
	}

	// Stage: Building
	if err := transition(core.DeploymentBuilding); err != nil {
		return failDeploy(err)
	}
	if err := engine.Build(ctx, buildReq, logWriter); err != nil {
		_ = os.RemoveAll(releaseDir)
		return failDeploy(err)
	}

	// Handle strategy: recreate stops the old instance BEFORE starting candidate
	// so exclusive GPU VRAM or fixed ports are freed cleanly.
	prevDeploymentID := app.ActiveDeploymentID
	if app.DeployStrategy == core.StrategyRecreate {
		fmt.Fprintf(logWriter, "[deploy] strategy=recreate: stopping previous active instance\n")
		_ = s.procMgr.StopApp(ctx, app.ID, process.DefaultShutdownGrace)
	}

	// Allocate port for candidate instance.
	desiredPort := app.DesiredPort
	if app.DeployStrategy == core.StrategyBlueGreen && desiredPort > 0 {
		// In blue-green mode, if active already holds desiredPort, fall back to ephemeral port
		// or reject conflict via PortAllocator.
	}
	assignedPort, err := s.ports.Allocate(desiredPort, s.procMgr.ActivePorts())
	if err != nil {
		return failDeploy(err)
	}
	dep.AssignedPort = assignedPort
	buildReq.Port = assignedPort

	spec, err := engine.ResolveLaunchSpec(buildReq)
	if err != nil {
		return failDeploy(err)
	}

	// Stage: Starting
	if err := transition(core.DeploymentStarting); err != nil {
		return failDeploy(err)
	}
	fmt.Fprintf(logWriter, "[deploy] starting candidate on 127.0.0.1:%d (%s)\n", assignedPort, spec.Command)

	candInst, err := s.procMgr.Start(ctx, process.StartRequest{
		AppID:         app.ID,
		DeploymentID:  dep.ID,
		Port:          assignedPort,
		RestartPolicy: app.RestartPolicy,
		Spec:          spec,
		OnStateChange: func(inst core.ProcessInstance) {
			_, _ = s.repo.UpdateProcessInstance(context.Background(), inst)
		},
	})
	if err != nil {
		return failDeploy(err)
	}
	_, _ = s.repo.CreateProcessInstance(ctx, candInst)

	// Stage: Checking Health
	if err := transition(core.DeploymentCheckingHealth); err != nil {
		_ = s.procMgr.Stop(ctx, candInst.ID, 2*time.Second)
		return failDeploy(err)
	}
	if err := WaitHealthy(ctx, assignedPort, app.HealthCheck, logWriter); err != nil {
		_ = s.procMgr.Stop(ctx, candInst.ID, 2*time.Second)
		if app.DeployStrategy == core.StrategyRecreate && prevDeploymentID != "" {
			fmt.Fprintf(logWriter, "[deploy] health check failed; attempting automatic recovery of previous release %s\n", prevDeploymentID)
			_ = dep.TransitionTo(core.DeploymentRollingBack, time.Now().UTC())
			dep, _ = s.repo.UpdateDeployment(ctx, dep)
			if rerr := s.startExistingDeployment(ctx, app, prevDeploymentID); rerr == nil {
				dep.ErrorMessage = err.Error()
				_ = dep.TransitionTo(core.DeploymentRolledBack, time.Now().UTC())
				dep, _ = s.repo.UpdateDeployment(ctx, dep)
				return dep, err
			}
		}
		return failDeploy(err)
	}

	// Stage: Promoting
	if err := transition(core.DeploymentPromoting); err != nil {
		_ = s.procMgr.Stop(ctx, candInst.ID, 2*time.Second)
		return failDeploy(err)
	}
	if s.proxy != nil {
		if err := s.proxy.UpdateAppUpstream(ctx, app.ID, assignedPort); err != nil {
			_ = s.procMgr.Stop(ctx, candInst.ID, 2*time.Second)
			return failDeploy(fmt.Errorf("update reverse proxy upstream: %w", err))
		}
	}

	prevInstID := s.procMgr.Promote(app.ID, candInst.ID)

	app.ActiveDeploymentID = dep.ID
	app.DesiredState = core.DesiredStateRunning
	app.IsDraft = false
	app.UpdatedAt = time.Now().UTC()
	if _, err := s.appRepo.UpdateApplication(ctx, app); err != nil {
		return failDeploy(fmt.Errorf("persist active deployment: %w", err))
	}

	if prevInstID != "" {
		fmt.Fprintf(logWriter, "[deploy] draining and stopping previous instance %s\n", prevInstID)
		_ = s.procMgr.Stop(ctx, prevInstID, process.DefaultShutdownGrace)
	}

	if err := transition(core.DeploymentSucceeded); err != nil {
		return failDeploy(err)
	}

	s.pruneOldReleases(ctx, app)
	s.recordAudit(ctx, actor, "deployment.succeeded", dep.ID, core.AuditSuccess, map[string]any{
		"app":    app.Name,
		"commit": shortSHA(dep.CommitSHA),
		"port":   assignedPort,
	})
	return dep, nil
}

func (s *DeploymentService) StartApp(ctx context.Context, actor, appIDOrName string) (core.ProcessInstance, error) {
	app, err := s.apps.Get(ctx, appIDOrName)
	if err != nil {
		return core.ProcessInstance{}, err
	}
	if inst, ok := s.procMgr.ActiveInstance(app.ID); ok && inst.Status == core.ProcessRunning {
		return inst, nil
	}
	if app.ActiveDeploymentID == "" {
		if app.IsDraft {
			return core.ProcessInstance{}, fmt.Errorf("%w: application %q is a draft and has no deployed release yet", core.ErrConflict, app.Name)
		}
		return core.ProcessInstance{}, fmt.Errorf("%w: application %q has no deployed release yet; run 'orbix deploy %s' first", core.ErrConflict, app.Name, app.Name)
	}
	if err := s.startExistingDeployment(ctx, app, app.ActiveDeploymentID); err != nil {
		return core.ProcessInstance{}, err
	}
	app.DesiredState = core.DesiredStateRunning
	app.UpdatedAt = time.Now().UTC()
	_, _ = s.appRepo.UpdateApplication(ctx, app)
	inst, _ := s.procMgr.ActiveInstance(app.ID)
	s.recordAudit(ctx, actor, "application.start", app.ID, core.AuditSuccess, map[string]any{"pid": inst.PID, "port": inst.Port})
	return inst, nil
}

func (s *DeploymentService) StopApp(ctx context.Context, actor, appIDOrName string) error {
	app, err := s.apps.Get(ctx, appIDOrName)
	if err != nil {
		return err
	}
	if err := s.procMgr.StopApp(ctx, app.ID, process.DefaultShutdownGrace); err != nil {
		return err
	}
	app.DesiredState = core.DesiredStateStopped
	app.UpdatedAt = time.Now().UTC()
	_, _ = s.appRepo.UpdateApplication(ctx, app)
	s.recordAudit(ctx, actor, "application.stop", app.ID, core.AuditSuccess, map[string]any{"name": app.Name})
	return nil
}

func (s *DeploymentService) RestartApp(ctx context.Context, actor, appIDOrName string) (core.ProcessInstance, error) {
	if err := s.StopApp(ctx, actor, appIDOrName); err != nil {
		return core.ProcessInstance{}, err
	}
	return s.StartApp(ctx, actor, appIDOrName)
}

func (s *DeploymentService) ListDeployments(ctx context.Context, appIDOrName string, limit int64) ([]core.Deployment, error) {
	app, err := s.apps.Get(ctx, appIDOrName)
	if err != nil {
		return nil, err
	}
	return s.repo.ListDeploymentsByApp(ctx, app.ID, limit)
}

func (s *DeploymentService) GetDeployment(ctx context.Context, deploymentID string) (core.Deployment, error) {
	return s.repo.GetDeploymentByID(ctx, deploymentID)
}

func (s *DeploymentService) AppMetrics(ctx context.Context, appIDOrName string) (core.ProcessMetrics, error) {
	app, err := s.apps.Get(ctx, appIDOrName)
	if err != nil {
		return core.ProcessMetrics{}, err
	}
	if m, ok := s.procMgr.Metrics(ctx, app.ID); ok {
		return m, nil
	}
	return core.ProcessMetrics{
		AppID:        app.ID,
		DeploymentID: app.ActiveDeploymentID,
		Status:       core.ProcessStopped,
	}, nil
}

// ObservedState returns the live in-memory OS process status, PID, and port for an application.
// It never assumes desired_state equals actual runtime state.
func (s *DeploymentService) ObservedState(appID string) (core.ProcessStatus, int, int) {
	if s == nil || s.procMgr == nil {
		return core.ProcessStopped, 0, 0
	}
	if inst, ok := s.procMgr.ActiveInstance(appID); ok {
		return inst.Status, inst.PID, inst.Port
	}
	return core.ProcessStopped, 0, 0
}

func (s *DeploymentService) startExistingDeployment(ctx context.Context, app core.Application, deploymentID string) error {
	return s.startExistingDeploymentWithMode(ctx, app, deploymentID, false)
}

func (s *DeploymentService) startExistingDeploymentWithMode(ctx context.Context, app core.Application, deploymentID string, bootMode bool) error {
	dep, err := s.repo.GetDeploymentByID(ctx, deploymentID)
	if err != nil {
		return err
	}
	if _, err := os.Stat(dep.ReleaseDir); err != nil {
		return fmt.Errorf("release directory missing (%s): %w", dep.ReleaseDir, err)
	}
	workDir, err := safeResolveWorkDir(dep.ReleaseDir, app.WorkingDir)
	if err != nil {
		return err
	}
	envMap, secretVals, err := s.envSvc.ResolveForProcess(ctx, app.ID)
	if err != nil {
		return err
	}
	s.logMgr.RegisterSecrets(app.ID, secretVals)

	if mergedApp, merr := applyReleaseManifest(workDir, app, envMap, false); merr == nil {
		app = mergedApp
	}

	engine, err := s.runtimes.Resolve(app.RuntimeType, workDir)
	if err != nil {
		return err
	}

	port, err := s.ports.Allocate(app.DesiredPort, s.procMgr.ActivePorts())
	if err != nil {
		return err
	}
	spec, err := engine.ResolveLaunchSpec(rt.BuildRequest{
		App:        app,
		ReleaseDir: dep.ReleaseDir,
		WorkDir:    workDir,
		Port:       port,
		Env:        envMap,
	})
	if err != nil {
		return err
	}

	var logWriter *os.File
	_ = logWriter
	streamWriter := s.logMgr.NewStreamWriter(app.ID, "system", "")
	defer streamWriter.Close()
	if bootMode {
		fmt.Fprintf(streamWriter, "[boot-recovery] starting release #%d on 127.0.0.1:%d (%s)\n", dep.SequenceNum, port, spec.Command)
	}

	inst, err := s.procMgr.Start(ctx, process.StartRequest{
		AppID:         app.ID,
		DeploymentID:  dep.ID,
		Port:          port,
		RestartPolicy: app.RestartPolicy,
		Spec:          spec,
		OnStateChange: func(p core.ProcessInstance) {
			_, _ = s.repo.UpdateProcessInstance(context.Background(), p)
		},
	})
	if err != nil {
		if bootMode {
			fmt.Fprintf(streamWriter, "[boot-recovery] process start failed: %v\n", err)
		}
		return err
	}
	_, _ = s.repo.CreateProcessInstance(ctx, inst)

	hc := app.HealthCheck
	if bootMode {
		// Cold OS reboots (Windows Defender / Windows Update / disk startup storms) frequently need
		// a longer warm-up window than warm deploys; guarantee at least 90s on boot recovery.
		if hc.IntervalSec <= 0 {
			hc.IntervalSec = 10
		}
		if hc.Retries <= 0 {
			hc.Retries = 3
		}
		if hc.IntervalSec*hc.Retries < 90 {
			hc.Retries = (90 + hc.IntervalSec - 1) / hc.IntervalSec
		}
	}

	if err := WaitHealthy(ctx, port, hc, streamWriter); err != nil {
		if bootMode {
			fmt.Fprintf(streamWriter, "[boot-recovery] health check failed: %v\n", err)
		}
		_ = s.procMgr.Stop(ctx, inst.ID, 2*time.Second)
		return err
	}
	if s.proxy != nil {
		if err := s.proxy.UpdateAppUpstream(ctx, app.ID, port); err != nil {
			if bootMode {
				// Never kill a healthy recovered process just because Caddy/network is still settling on boot.
				fmt.Fprintf(streamWriter, "[boot-recovery] warning: proxy route sync deferred: %v\n", err)
				s.logger.Warn("proxy sync failed during boot recovery; keeping app running and deferring route sync",
					slog.String("app", app.Name),
					slog.String("error", err.Error()),
				)
			} else {
				_ = s.procMgr.Stop(ctx, inst.ID, 2*time.Second)
				return err
			}
		}
	}
	prev := s.procMgr.Promote(app.ID, inst.ID)
	if prev != "" {
		_ = s.procMgr.Stop(ctx, prev, process.DefaultShutdownGrace)
	}
	if bootMode {
		fmt.Fprintf(streamWriter, "[boot-recovery] application recovered (pid=%d, port=%d)\n", inst.PID, port)
	}
	return nil
}

func (s *DeploymentService) pruneOldReleases(ctx context.Context, app core.Application) {
	keep := app.KeepReleases
	if keep < 1 {
		keep = 3
	}
	deployments, err := s.repo.ListDeploymentsByApp(ctx, app.ID, 100)
	if err != nil {
		return
	}
	protectedDirs := make(map[string]bool)
	for _, d := range deployments {
		if d.ID == app.ActiveDeploymentID && d.ReleaseDir != "" {
			protectedDirs[filepath.Clean(d.ReleaseDir)] = true
		}
	}
	retained := 0
	for _, d := range deployments {
		cleanDir := filepath.Clean(d.ReleaseDir)
		if d.ID == app.ActiveDeploymentID || protectedDirs[cleanDir] {
			retained++
			continue
		}
		if d.Status == core.DeploymentSucceeded {
			retained++
			if retained <= keep {
				protectedDirs[cleanDir] = true
				continue
			}
		}
		if d.ReleaseDir != "" && !protectedDirs[cleanDir] && strings.HasPrefix(cleanDir, filepath.Clean(s.releasesDir)) {
			_ = os.RemoveAll(d.ReleaseDir)
		}
	}
}

// Avoid copying host-specific dependencies. The copied manifest is still authoritative.
func (s *DeploymentService) isLocalNodeApp(app core.Application) bool {
	if app.RuntimeType != core.RuntimeAuto {
		return app.RuntimeType == core.RuntimeNode
	}
	dir, err := safeResolveWorkDir(app.LocalPath, app.WorkingDir)
	if err != nil {
		return false
	}
	candidate, err := applyReleaseManifest(dir, app, make(map[string]string), false)
	if err != nil {
		return false
	}
	engine, err := s.runtimes.Resolve(candidate.RuntimeType, dir)
	return err == nil && engine.Type() == core.RuntimeNode
}

func safeResolveWorkDir(releaseDir, workingDir string) (string, error) {
	if workingDir == "" || workingDir == "." {
		return releaseDir, nil
	}
	absRelease, err := filepath.Abs(releaseDir)
	if err != nil {
		return "", err
	}
	candidate, err := filepath.Abs(filepath.Join(absRelease, workingDir))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(absRelease, candidate)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", errors.New("working directory escapes release root")
	}
	return candidate, nil
}

func shortSHA(sha string) string {
	if len(sha) > 10 {
		return sha[:10]
	}
	return sha
}

func (s *DeploymentService) recordAudit(ctx context.Context, actor, action, resourceID string, outcome core.AuditOutcome, meta map[string]any) {
	if s.audit == nil {
		return
	}
	if actor == "" {
		actor = "api"
	}
	raw, _ := json.Marshal(meta)
	_ = s.audit.InsertAuditEvent(ctx, core.AuditEvent{
		ID:           uuid.NewString(),
		Actor:        actor,
		Action:       action,
		ResourceType: "deployment",
		ResourceID:   resourceID,
		Outcome:      outcome,
		MetadataJSON: string(raw),
		CreatedAt:    time.Now().UTC(),
	})
}
