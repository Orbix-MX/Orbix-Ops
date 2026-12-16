package service

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/process"
	rt "github.com/orbix-deploy/orbix-deploy/internal/adapter/runtime"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

func (s *DeploymentService) registerCancel(deploymentID string, cancel context.CancelFunc) {
	s.cancelsMu.Lock()
	s.cancels[deploymentID] = cancel
	s.cancelsMu.Unlock()
}

func (s *DeploymentService) clearCancel(deploymentID string) {
	s.cancelsMu.Lock()
	if cancel, ok := s.cancels[deploymentID]; ok {
		cancel()
		delete(s.cancels, deploymentID)
	}
	s.cancelsMu.Unlock()
}

// CancelDeployment cancels an active in-flight deployment by ID.
func (s *DeploymentService) CancelDeployment(ctx context.Context, actor, deploymentID string) (core.Deployment, error) {
	dep, err := s.repo.GetDeploymentByID(ctx, deploymentID)
	if err != nil {
		return core.Deployment{}, err
	}
	if dep.Status.IsTerminal() {
		return core.Deployment{}, fmt.Errorf("%w: deployment %s is already in terminal state %q", core.ErrInvalidTransition, deploymentID, dep.Status)
	}

	s.cancelsMu.Lock()
	cancel, active := s.cancels[deploymentID]
	s.cancelsMu.Unlock()
	if active {
		cancel()
		// Wait briefly for in-flight goroutine to persist cancelled status.
		for i := 0; i < 20; i++ {
			updated, uerr := s.repo.GetDeploymentByID(ctx, deploymentID)
			if uerr == nil && updated.Status.IsTerminal() {
				return updated, nil
			}
			time.Sleep(100 * time.Millisecond)
		}
	}

	_ = dep.TransitionTo(core.DeploymentCancelled, time.Now().UTC())
	dep.ErrorMessage = "cancelled by " + actor
	updated, err := s.repo.UpdateDeployment(ctx, dep)
	if err != nil {
		return core.Deployment{}, err
	}
	s.recordAudit(ctx, actor, "deployment.cancelled", dep.ID, core.AuditSuccess, nil)
	return updated, nil
}

// Rollback promotes a previously retained immutable release (either explicit targetDeploymentID
// or the most recent succeeded deployment prior to the active release), validating health checks
// and switching Caddy atomically.
func (s *DeploymentService) Rollback(ctx context.Context, actor, appIDOrName, targetDeploymentID string) (core.Deployment, error) {
	app, err := s.apps.Get(ctx, appIDOrName)
	if err != nil {
		return core.Deployment{}, err
	}
	if !s.acquireAppLock(app.ID) {
		return core.Deployment{}, fmt.Errorf("%w: another deployment or rollback is already in progress for %q", core.ErrConflict, app.Name)
	}
	defer s.releaseAppLock(app.ID)

	target, err := s.resolveRollbackTarget(ctx, app, targetDeploymentID)
	if err != nil {
		return core.Deployment{}, err
	}
	if target.ReleaseDir == "" || !dirExists(target.ReleaseDir) {
		return core.Deployment{}, fmt.Errorf("%w: target release directory %q no longer exists on disk", core.ErrConflict, target.ReleaseDir)
	}

	seq, err := s.repo.NextDeploymentSequence(ctx, app.ID)
	if err != nil {
		return core.Deployment{}, err
	}

	rollbackID := uuid.NewString()
	logPath := s.logMgr.DeploymentLogPath(rollbackID)
	dep := core.Deployment{
		ID:            rollbackID,
		AppID:         app.ID,
		SequenceNum:   seq,
		CommitSHA:     target.CommitSHA,
		CommitMessage: fmt.Sprintf("rollback to #%d (%s)", target.SequenceNum, target.CommitMessage),
		TriggerType:   core.TriggerRollback,
		Status:        core.DeploymentQueued,
		ReleaseDir:    target.ReleaseDir,
		LogPath:       logPath,
		CreatedAt:     time.Now().UTC(),
	}
	dep, err = s.repo.CreateDeployment(ctx, dep)
	if err != nil {
		return core.Deployment{}, err
	}

	logWriter := s.logMgr.NewStreamWriter(app.ID, "deploy", logPath)
	defer logWriter.Close()

	failRollback := func(stageErr error) (core.Deployment, error) {
		fmt.Fprintf(logWriter, "[rollback] FAILED: %v\n", stageErr)
		dep.ErrorMessage = stageErr.Error()
		_ = dep.TransitionTo(core.DeploymentFailed, time.Now().UTC())
		updated, uerr := s.repo.UpdateDeployment(context.Background(), dep)
		if uerr == nil {
			dep = updated
		}
		s.recordAudit(context.Background(), actor, "deployment.rollback.failed", dep.ID, core.AuditFailure, map[string]any{
			"app":    app.Name,
			"target": target.ID,
			"error":  stageErr.Error(),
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
		fmt.Fprintf(logWriter, "[rollback] stage -> %s\n", next)
		return nil
	}

	if err := transition(core.DeploymentPreparing); err != nil {
		return failRollback(err)
	}

	workDir, err := safeResolveWorkDir(target.ReleaseDir, app.WorkingDir)
	if err != nil {
		return failRollback(err)
	}
	envMap, secretVals, err := s.envSvc.ResolveForProcess(ctx, app.ID)
	if err != nil {
		return failRollback(err)
	}
	s.logMgr.RegisterSecrets(app.ID, secretVals)

	if manifestPath := filepath.Join(workDir, "orbix.yaml"); fileExists(manifestPath) {
		if raw, merr := os.ReadFile(manifestPath); merr == nil {
			if manifest, perr := core.ParseManifest(raw); perr == nil {
				app = manifest.MergeIntoApplication(app)
				for k, v := range manifest.Env {
					if _, exists := envMap[k]; !exists {
						envMap[k] = v
					}
				}
			}
		}
	}

	engine, err := s.runtimes.Resolve(app.RuntimeType, workDir)
	if err != nil {
		return failRollback(err)
	}

	if app.DeployStrategy == core.StrategyRecreate {
		_ = s.procMgr.StopApp(ctx, app.ID, process.DefaultShutdownGrace)
	}

	assignedPort, err := s.ports.Allocate(app.DesiredPort, s.procMgr.ActivePorts())
	if err != nil {
		return failRollback(err)
	}
	dep.AssignedPort = assignedPort

	spec, err := engine.ResolveLaunchSpec(rt.BuildRequest{
		App:        app,
		ReleaseDir: target.ReleaseDir,
		WorkDir:    workDir,
		Port:       assignedPort,
		Env:        envMap,
	})
	if err != nil {
		return failRollback(err)
	}

	if err := transition(core.DeploymentStarting); err != nil {
		return failRollback(err)
	}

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
		return failRollback(err)
	}
	_, _ = s.repo.CreateProcessInstance(ctx, candInst)

	if err := transition(core.DeploymentCheckingHealth); err != nil {
		_ = s.procMgr.Stop(ctx, candInst.ID, 2*time.Second)
		return failRollback(err)
	}
	if err := WaitHealthy(ctx, assignedPort, app.HealthCheck, logWriter); err != nil {
		_ = s.procMgr.Stop(ctx, candInst.ID, 2*time.Second)
		return failRollback(err)
	}

	if err := transition(core.DeploymentPromoting); err != nil {
		_ = s.procMgr.Stop(ctx, candInst.ID, 2*time.Second)
		return failRollback(err)
	}
	if s.proxy != nil {
		if err := s.proxy.UpdateAppUpstream(ctx, app.ID, assignedPort); err != nil {
			_ = s.procMgr.Stop(ctx, candInst.ID, 2*time.Second)
			return failRollback(err)
		}
	}

	prevInstID := s.procMgr.Promote(app.ID, candInst.ID)
	app.ActiveDeploymentID = dep.ID
	app.DesiredState = core.DesiredStateRunning
	app.UpdatedAt = time.Now().UTC()
	if _, err := s.appRepo.UpdateApplication(ctx, app); err != nil {
		return failRollback(err)
	}
	if prevInstID != "" {
		_ = s.procMgr.Stop(ctx, prevInstID, process.DefaultShutdownGrace)
	}

	if err := transition(core.DeploymentSucceeded); err != nil {
		return failRollback(err)
	}
	s.recordAudit(ctx, actor, "deployment.rollback.succeeded", dep.ID, core.AuditSuccess, map[string]any{
		"app":        app.Name,
		"target_seq": target.SequenceNum,
		"port":       assignedPort,
	})
	return dep, nil
}

func (s *DeploymentService) resolveRollbackTarget(ctx context.Context, app core.Application, targetID string) (core.Deployment, error) {
	if targetID != "" {
		d, err := s.repo.GetDeploymentByID(ctx, targetID)
		if err != nil {
			return core.Deployment{}, err
		}
		if d.AppID != app.ID {
			return core.Deployment{}, fmt.Errorf("%w: deployment %s does not belong to app %q", core.ErrValidation, targetID, app.Name)
		}
		if d.Status != core.DeploymentSucceeded {
			return core.Deployment{}, fmt.Errorf("%w: cannot rollback to non-succeeded deployment %s (status=%s)", core.ErrValidation, targetID, d.Status)
		}
		return d, nil
	}

	activeReleaseDir := ""
	if app.ActiveDeploymentID != "" {
		if cur, err := s.repo.GetDeploymentByID(ctx, app.ActiveDeploymentID); err == nil {
			activeReleaseDir = filepath.Clean(cur.ReleaseDir)
		}
	}

	history, err := s.repo.ListDeploymentsByApp(ctx, app.ID, 50)
	if err != nil {
		return core.Deployment{}, err
	}
	for _, d := range history {
		if d.ID == app.ActiveDeploymentID {
			continue
		}
		if d.Status != core.DeploymentSucceeded || d.ReleaseDir == "" {
			continue
		}
		if filepath.Clean(d.ReleaseDir) == activeReleaseDir {
			continue
		}
		if dirExists(d.ReleaseDir) {
			return d, nil
		}
	}
	return core.Deployment{}, fmt.Errorf("%w: no previous retained succeeded release available to rollback for %q", core.ErrNotFound, app.Name)
}

// ReconcileOnBoot marks interrupted in-flight deployments/jobs and stale pre-reboot
// process rows as failed/stopped in SQLite. It is fast and safe to run synchronously before serving HTTP.
func (s *DeploymentService) ReconcileOnBoot(ctx context.Context) {
	now := time.Now().UTC()
	failedDeps, failedJobs, err := s.repo.FailInFlightOnBoot(ctx, "interrupted by daemon restart", now)
	if err != nil {
		s.logger.Warn("boot crash reconciliation failed", slog.String("error", err.Error()))
	} else if failedDeps > 0 || failedJobs > 0 {
		s.logger.Info("reconciled interrupted deployments on boot",
			slog.Int64("failed_deployments", failedDeps),
			slog.Int64("failed_jobs", failedJobs),
		)
	}
}

// RecoverOnBoot reconciles interrupted in-flight deployments/jobs and synchronously runs
// a single recovery pass for applications whose desired_state is 'running'.
func (s *DeploymentService) RecoverOnBoot(ctx context.Context) {
	s.ReconcileOnBoot(ctx)
	_, _ = s.recoverPendingAppsOnce(ctx)
}

// StartBootRecovery reconciles SQLite state synchronously and then recovers persistent
// applications asynchronously with exponential backoff retries so transient OS reboot
// storms (slow disk, Defender, delayed networking, or external dependencies) never leave
// desired-running apps permanently stopped.
func (s *DeploymentService) StartBootRecovery(ctx context.Context, onRecovered func(context.Context)) {
	s.ReconcileOnBoot(ctx)
	retryDelays := []time.Duration{
		10 * time.Second,
		30 * time.Second,
		60 * time.Second,
		2 * time.Minute,
		5 * time.Minute,
	}
	go s.runBootRecoveryLoop(ctx, retryDelays, onRecovered)
}

func (s *DeploymentService) runBootRecoveryLoop(ctx context.Context, retryDelays []time.Duration, onRecovered func(context.Context)) {
	for attempt := 0; attempt <= len(retryDelays); attempt++ {
		if ctx.Err() != nil {
			return
		}
		recovered, failed := s.recoverPendingAppsOnce(ctx)
		if recovered > 0 && onRecovered != nil {
			onRecovered(ctx)
		}
		if failed == 0 {
			return
		}
		if attempt >= len(retryDelays) {
			s.logger.Error("boot recovery exhausted retries with apps still stopped", slog.Int("failed_apps", failed))
			return
		}
		delay := retryDelays[attempt]
		s.logger.Warn("boot recovery will retry stopped apps",
			slog.Int("failed_apps", failed),
			slog.Int("next_attempt", attempt+2),
			slog.Duration("backoff", delay),
		)
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

func (s *DeploymentService) recoverPendingAppsOnce(ctx context.Context) (recoveredCount int, failedCount int) {
	apps, err := s.appRepo.ListApplications(ctx)
	if err != nil {
		s.logger.Warn("failed to list apps for boot recovery", slog.String("error", err.Error()))
		return 0, 1
	}
	for _, app := range apps {
		if ctx.Err() != nil {
			return recoveredCount, failedCount
		}
		if app.IsDraft || app.DesiredState != core.DesiredStateRunning || app.ActiveDeploymentID == "" {
			continue
		}
		if inst, ok := s.procMgr.ActiveInstance(app.ID); ok && inst.Status == core.ProcessRunning {
			continue
		}
		s.logger.Info("recovering persistent application on boot",
			slog.String("app", app.Name),
			slog.String("deployment_id", app.ActiveDeploymentID),
		)
		if err := s.startExistingDeploymentWithMode(ctx, app, app.ActiveDeploymentID, true); err != nil {
			failedCount++
			s.logger.Error("failed to recover app on boot",
				slog.String("app", app.Name),
				slog.String("error", err.Error()),
			)
		} else {
			recoveredCount++
		}
	}
	return recoveredCount, failedCount
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func applyReleaseManifest(workDir string, app core.Application, envMap map[string]string, validateSecrets bool) (core.Application, error) {
	manifestPath := filepath.Join(workDir, "orbix.yaml")
	if !fileExists(manifestPath) {
		return app, nil
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return app, fmt.Errorf("read orbix.yaml: %w", err)
	}
	manifest, err := core.ParseManifest(raw)
	if err != nil {
		return app, err
	}
	merged := manifest.MergeIntoApplication(app)
	for k, v := range manifest.Env {
		if _, exists := envMap[k]; !exists {
			envMap[k] = v
		}
	}
	if validateSecrets {
		if err := manifest.ValidateRequiredSecrets(envMap); err != nil {
			return merged, err
		}
	}
	return merged, nil
}
