package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite/sqlcgen"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

func (s *Store) NextDeploymentSequence(ctx context.Context, appID string) (int64, error) {
	seq, err := s.q.NextDeploymentSequence(ctx, appID)
	if err != nil {
		return 0, mapSQLiteError(err)
	}
	return seq, nil
}

func (s *Store) CreateDeployment(ctx context.Context, d core.Deployment) (core.Deployment, error) {
	row, err := s.q.CreateDeployment(ctx, sqlcgen.CreateDeploymentParams{
		ID:            d.ID,
		AppID:         d.AppID,
		SequenceNum:   d.SequenceNum,
		CommitSha:     d.CommitSHA,
		CommitMessage: d.CommitMessage,
		TriggerType:   string(d.TriggerType),
		Status:        string(d.Status),
		ReleaseDir:    d.ReleaseDir,
		AssignedPort:  int64(d.AssignedPort),
		ErrorMessage:  d.ErrorMessage,
		LogPath:       d.LogPath,
		StartedAt:     nullTime(d.StartedAt),
		FinishedAt:    nullTime(d.FinishedAt),
		CreatedAt:     formatTime(d.CreatedAt),
	})
	if err != nil {
		return core.Deployment{}, mapSQLiteError(err)
	}
	return toCoreDeployment(row)
}

func (s *Store) GetDeploymentByID(ctx context.Context, id string) (core.Deployment, error) {
	row, err := s.q.GetDeploymentByID(ctx, id)
	if err != nil {
		return core.Deployment{}, mapSQLiteError(err)
	}
	return toCoreDeployment(row)
}

func (s *Store) ListDeploymentsByApp(ctx context.Context, appID string, limit int64) ([]core.Deployment, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.q.ListDeploymentsByApp(ctx, sqlcgen.ListDeploymentsByAppParams{
		AppID: appID,
		Limit: limit,
	})
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	out := make([]core.Deployment, 0, len(rows))
	for _, r := range rows {
		d, err := toCoreDeployment(r)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

func (s *Store) UpdateDeployment(ctx context.Context, d core.Deployment) (core.Deployment, error) {
	row, err := s.q.UpdateDeploymentStatus(ctx, sqlcgen.UpdateDeploymentStatusParams{
		Status:        string(d.Status),
		CommitSha:     d.CommitSHA,
		CommitMessage: d.CommitMessage,
		ReleaseDir:    d.ReleaseDir,
		AssignedPort:  int64(d.AssignedPort),
		ErrorMessage:  d.ErrorMessage,
		LogPath:       d.LogPath,
		StartedAt:     nullTime(d.StartedAt),
		FinishedAt:    nullTime(d.FinishedAt),
		ID:            d.ID,
	})
	if err != nil {
		return core.Deployment{}, mapSQLiteError(err)
	}
	return toCoreDeployment(row)
}

func (s *Store) CreateProcessInstance(ctx context.Context, p core.ProcessInstance) (core.ProcessInstance, error) {
	row, err := s.q.CreateProcessInstance(ctx, sqlcgen.CreateProcessInstanceParams{
		ID:                  p.ID,
		AppID:               p.AppID,
		DeploymentID:        p.DeploymentID,
		Pid:                 int64(p.PID),
		Port:                int64(p.Port),
		Status:              string(p.Status),
		RestartCount:        int64(p.RestartCount),
		StartedAt:           formatTime(p.StartedAt),
		StoppedAt:           nullTime(p.StoppedAt),
		LastHealthStatus:    p.LastHealthStatus,
		LastHealthCheckedAt: nullTime(p.LastHealthCheckedAt),
	})
	if err != nil {
		return core.ProcessInstance{}, mapSQLiteError(err)
	}
	return toCoreProcessInstance(row)
}

func (s *Store) UpdateProcessInstance(ctx context.Context, p core.ProcessInstance) (core.ProcessInstance, error) {
	row, err := s.q.UpdateProcessInstance(ctx, sqlcgen.UpdateProcessInstanceParams{
		Pid:                 int64(p.PID),
		Status:              string(p.Status),
		RestartCount:        int64(p.RestartCount),
		StoppedAt:           nullTime(p.StoppedAt),
		LastHealthStatus:    p.LastHealthStatus,
		LastHealthCheckedAt: nullTime(p.LastHealthCheckedAt),
		ID:                  p.ID,
	})
	if err != nil {
		return core.ProcessInstance{}, mapSQLiteError(err)
	}
	return toCoreProcessInstance(row)
}

func (s *Store) GetLatestProcessInstanceByApp(ctx context.Context, appID string) (core.ProcessInstance, error) {
	row, err := s.q.GetLatestProcessInstanceByApp(ctx, appID)
	if err != nil {
		return core.ProcessInstance{}, mapSQLiteError(err)
	}
	return toCoreProcessInstance(row)
}

func toCoreDeployment(r sqlcgen.Deployment) (core.Deployment, error) {
	createdAt, err := parseTime(r.CreatedAt)
	if err != nil {
		return core.Deployment{}, err
	}
	startedAt, err := parseNullTime(r.StartedAt)
	if err != nil {
		return core.Deployment{}, err
	}
	finishedAt, err := parseNullTime(r.FinishedAt)
	if err != nil {
		return core.Deployment{}, err
	}
	return core.Deployment{
		ID:            r.ID,
		AppID:         r.AppID,
		SequenceNum:   r.SequenceNum,
		CommitSHA:     r.CommitSha,
		CommitMessage: r.CommitMessage,
		TriggerType:   core.TriggerType(r.TriggerType),
		Status:        core.DeploymentStatus(r.Status),
		ReleaseDir:    r.ReleaseDir,
		AssignedPort:  int(r.AssignedPort),
		ErrorMessage:  r.ErrorMessage,
		LogPath:       r.LogPath,
		StartedAt:     startedAt,
		FinishedAt:    finishedAt,
		CreatedAt:     createdAt,
	}, nil
}

func toCoreProcessInstance(r sqlcgen.ProcessInstance) (core.ProcessInstance, error) {
	startedAt, err := parseTime(r.StartedAt)
	if err != nil {
		return core.ProcessInstance{}, err
	}
	stoppedAt, err := parseNullTime(r.StoppedAt)
	if err != nil {
		return core.ProcessInstance{}, err
	}
	checkedAt, err := parseNullTime(r.LastHealthCheckedAt)
	if err != nil {
		return core.ProcessInstance{}, err
	}
	return core.ProcessInstance{
		ID:                  r.ID,
		AppID:               r.AppID,
		DeploymentID:        r.DeploymentID,
		PID:                 int(r.Pid),
		Port:                int(r.Port),
		Status:              core.ProcessStatus(r.Status),
		RestartCount:        int(r.RestartCount),
		StartedAt:           startedAt,
		StoppedAt:           stoppedAt,
		LastHealthStatus:    r.LastHealthStatus,
		LastHealthCheckedAt: checkedAt,
	}, nil
}

func nullTime(t *time.Time) sql.NullString {
	if t == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: formatTime(*t), Valid: true}
}

func parseNullTime(ns sql.NullString) (*time.Time, error) {
	if !ns.Valid || ns.String == "" {
		return nil, nil
	}
	t, err := parseTime(ns.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}
