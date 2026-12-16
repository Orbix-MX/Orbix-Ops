package sqlite

import (
	"context"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite/sqlcgen"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

func (s *Store) InsertWebhookEvent(ctx context.Context, ev core.WebhookEvent) (core.WebhookEvent, error) {
	row, err := s.q.InsertWebhookEvent(ctx, sqlcgen.InsertWebhookEventParams{
		ID:             ev.ID,
		AppID:          ev.AppID,
		DeliveryID:     ev.DeliveryID,
		Provider:       ev.Provider,
		EventType:      ev.EventType,
		Branch:         ev.Branch,
		CommitSha:      ev.CommitSHA,
		SignatureValid: boolToInt(ev.SignatureValid),
		Status:         string(ev.Status),
		Reason:         ev.Reason,
		DeploymentID:   ev.DeploymentID,
		ReceivedAt:     formatTime(ev.ReceivedAt),
	})
	if err != nil {
		return core.WebhookEvent{}, mapSQLiteError(err)
	}
	return toCoreWebhookEvent(row)
}

func (s *Store) GetWebhookEventByDeliveryID(ctx context.Context, deliveryID string) (core.WebhookEvent, error) {
	row, err := s.q.GetWebhookEventByDeliveryID(ctx, deliveryID)
	if err != nil {
		return core.WebhookEvent{}, mapSQLiteError(err)
	}
	return toCoreWebhookEvent(row)
}

func (s *Store) ListWebhookEventsByApp(ctx context.Context, appID string, limit int64) ([]core.WebhookEvent, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.q.ListWebhookEventsByApp(ctx, sqlcgen.ListWebhookEventsByAppParams{
		AppID: appID,
		Limit: limit,
	})
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	out := make([]core.WebhookEvent, 0, len(rows))
	for _, r := range rows {
		ev, err := toCoreWebhookEvent(r)
		if err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, nil
}

func (s *Store) CreateDeploymentJob(ctx context.Context, job core.DeploymentJob) (core.DeploymentJob, error) {
	row, err := s.q.CreateDeploymentJob(ctx, sqlcgen.CreateDeploymentJobParams{
		ID:           job.ID,
		AppID:        job.AppID,
		DeploymentID: job.DeploymentID,
		TriggerType:  string(job.TriggerType),
		Status:       string(job.Status),
		Attempts:     int64(job.Attempts),
		MaxAttempts:  int64(job.MaxAttempts),
		LastError:    job.LastError,
		CreatedAt:    formatTime(job.CreatedAt),
		StartedAt:    nullTime(job.StartedAt),
		FinishedAt:   nullTime(job.FinishedAt),
	})
	if err != nil {
		return core.DeploymentJob{}, mapSQLiteError(err)
	}
	return toCoreDeploymentJob(row)
}

func (s *Store) GetNextQueuedDeploymentJob(ctx context.Context) (core.DeploymentJob, error) {
	row, err := s.q.GetNextQueuedDeploymentJob(ctx)
	if err != nil {
		return core.DeploymentJob{}, mapSQLiteError(err)
	}
	return toCoreDeploymentJob(row)
}

func (s *Store) UpdateDeploymentJob(ctx context.Context, job core.DeploymentJob) (core.DeploymentJob, error) {
	row, err := s.q.UpdateDeploymentJob(ctx, sqlcgen.UpdateDeploymentJobParams{
		DeploymentID: job.DeploymentID,
		Status:       string(job.Status),
		Attempts:     int64(job.Attempts),
		LastError:    job.LastError,
		StartedAt:    nullTime(job.StartedAt),
		FinishedAt:   nullTime(job.FinishedAt),
		ID:           job.ID,
	})
	if err != nil {
		return core.DeploymentJob{}, mapSQLiteError(err)
	}
	return toCoreDeploymentJob(row)
}

func (s *Store) FailInFlightOnBoot(ctx context.Context, reason string, now time.Time) (int64, int64, error) {
	ts := nullTime(&now)
	deps, err := s.q.FailInFlightDeployments(ctx, sqlcgen.FailInFlightDeploymentsParams{
		ErrorMessage: reason,
		FinishedAt:   ts,
	})
	if err != nil {
		return 0, 0, mapSQLiteError(err)
	}
	jobs, err := s.q.FailInFlightDeploymentJobs(ctx, sqlcgen.FailInFlightDeploymentJobsParams{
		LastError:  reason,
		FinishedAt: ts,
	})
	if err != nil {
		return deps, 0, mapSQLiteError(err)
	}
	_, _ = s.q.MarkStaleProcessesStopped(ctx, ts)
	return deps, jobs, nil
}

func toCoreWebhookEvent(r sqlcgen.WebhookEvent) (core.WebhookEvent, error) {
	ts, err := parseTime(r.ReceivedAt)
	if err != nil {
		return core.WebhookEvent{}, err
	}
	return core.WebhookEvent{
		ID:             r.ID,
		AppID:          r.AppID,
		DeliveryID:     r.DeliveryID,
		Provider:       r.Provider,
		EventType:      r.EventType,
		Branch:         r.Branch,
		CommitSHA:      r.CommitSha,
		SignatureValid: r.SignatureValid == 1,
		Status:         core.WebhookEventStatus(r.Status),
		Reason:         r.Reason,
		DeploymentID:   r.DeploymentID,
		ReceivedAt:     ts,
	}, nil
}

func toCoreDeploymentJob(r sqlcgen.DeploymentJob) (core.DeploymentJob, error) {
	createdAt, err := parseTime(r.CreatedAt)
	if err != nil {
		return core.DeploymentJob{}, err
	}
	startedAt, err := parseNullTime(r.StartedAt)
	if err != nil {
		return core.DeploymentJob{}, err
	}
	finishedAt, err := parseNullTime(r.FinishedAt)
	if err != nil {
		return core.DeploymentJob{}, err
	}
	return core.DeploymentJob{
		ID:           r.ID,
		AppID:        r.AppID,
		DeploymentID: r.DeploymentID,
		TriggerType:  core.TriggerType(r.TriggerType),
		Status:       core.JobStatus(r.Status),
		Attempts:     int(r.Attempts),
		MaxAttempts:  int(r.MaxAttempts),
		LastError:    r.LastError,
		CreatedAt:    createdAt,
		StartedAt:    startedAt,
		FinishedAt:   finishedAt,
	}, nil
}
