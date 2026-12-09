package service

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

type JobRepository interface {
	CreateDeploymentJob(ctx context.Context, job core.DeploymentJob) (core.DeploymentJob, error)
	GetNextQueuedDeploymentJob(ctx context.Context) (core.DeploymentJob, error)
	UpdateDeploymentJob(ctx context.Context, job core.DeploymentJob) (core.DeploymentJob, error)
}

// JobWorker processes durable deployment jobs stored in SQLite sequentially/asynchronously.
type JobWorker struct {
	repo   JobRepository
	deploy *DeploymentService
	logger *slog.Logger

	wakeCh chan struct{}
	mu     sync.Mutex
	stop   context.CancelFunc
	done   chan struct{}
}

func NewJobWorker(repo JobRepository, deploy *DeploymentService, logger *slog.Logger) *JobWorker {
	if logger == nil {
		logger = slog.Default()
	}
	return &JobWorker{
		repo:   repo,
		deploy: deploy,
		logger: logger,
		wakeCh: make(chan struct{}, 1),
	}
}

func (w *JobWorker) Enqueue(ctx context.Context, appID string, trigger core.TriggerType) (core.DeploymentJob, error) {
	job := core.DeploymentJob{
		ID:          uuid.NewString(),
		AppID:       appID,
		TriggerType: trigger,
		Status:      core.JobQueued,
		Attempts:    0,
		MaxAttempts: 2,
		CreatedAt:   time.Now().UTC(),
	}
	created, err := w.repo.CreateDeploymentJob(ctx, job)
	if err != nil {
		return core.DeploymentJob{}, err
	}
	select {
	case w.wakeCh <- struct{}{}:
	default:
	}
	return created, nil
}

func (w *JobWorker) Start(parent context.Context) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stop != nil {
		return
	}
	ctx, cancel := context.WithCancel(parent)
	w.stop = cancel
	w.done = make(chan struct{})

	go func() {
		defer close(w.done)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()

		for {
			w.drainQueue(ctx)
			select {
			case <-ctx.Done():
				return
			case <-w.wakeCh:
			case <-ticker.C:
			}
		}
	}()
}

func (w *JobWorker) Stop() {
	w.mu.Lock()
	cancel := w.stop
	done := w.done
	w.stop = nil
	w.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

func (w *JobWorker) drainQueue(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		job, err := w.repo.GetNextQueuedDeploymentJob(ctx)
		if err != nil {
			if !errors.Is(err, core.ErrNotFound) {
				w.logger.Warn("poll deployment_jobs failed", slog.String("error", err.Error()))
			}
			return
		}
		w.executeJob(ctx, job)
	}
}

func (w *JobWorker) executeJob(ctx context.Context, job core.DeploymentJob) {
	now := time.Now().UTC()
	job.Status = core.JobRunning
	job.Attempts++
	job.StartedAt = &now
	job, err := w.repo.UpdateDeploymentJob(ctx, job)
	if err != nil {
		w.logger.Error("mark deployment job running failed", slog.String("job_id", job.ID), slog.String("error", err.Error()))
		return
	}

	dep, depErr := w.deploy.Deploy(ctx, string(job.TriggerType), job.AppID, job.TriggerType)
	finished := time.Now().UTC()
	job.DeploymentID = dep.ID

	if depErr != nil {
		job.LastError = depErr.Error()
		// Retry once on transient per-app concurrency conflict.
		if errors.Is(depErr, core.ErrConflict) && job.Attempts < job.MaxAttempts {
			job.Status = core.JobQueued
			job.FinishedAt = nil
			_, _ = w.repo.UpdateDeploymentJob(ctx, job)
			time.Sleep(1 * time.Second)
			return
		}
		job.Status = core.JobFailed
		job.FinishedAt = &finished
		_, _ = w.repo.UpdateDeploymentJob(context.Background(), job)
		return
	}

	job.Status = core.JobCompleted
	job.FinishedAt = &finished
	_, _ = w.repo.UpdateDeploymentJob(context.Background(), job)
}
