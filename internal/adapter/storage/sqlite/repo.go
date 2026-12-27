package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite/sqlcgen"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

// Store implements persistence repositories over SQLite using sqlc generated queries.
type Store struct {
	db *sql.DB
	q  *sqlcgen.Queries
}

func NewStore(db *sql.DB) *Store {
	return &Store{
		db: db,
		q:  sqlcgen.New(db),
	}
}

func (s *Store) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

func (s *Store) CreateApplication(ctx context.Context, app core.Application) (core.Application, error) {
	sourceType := string(app.SourceType)
	if sourceType == "" {
		sourceType = string(core.SourceGit)
	}
	row, err := s.q.CreateApplication(ctx, sqlcgen.CreateApplicationParams{
		ID:                     app.ID,
		Name:                   app.Name,
		Description:            app.Description,
		SourceType:             sourceType,
		LocalPath:              app.LocalPath,
		RepoUrl:                app.RepoURL,
		Branch:                 app.Branch,
		RuntimeType:            string(app.RuntimeType),
		RuntimeVersion:         app.RuntimeVersion,
		WorkingDir:             app.WorkingDir,
		InstallCmd:             app.InstallCmd,
		BuildCmd:               app.BuildCmd,
		StartCmd:               app.StartCmd,
		DeployStrategy:         string(app.DeployStrategy),
		DesiredPort:            int64(app.DesiredPort),
		HealthCheckPath:        app.HealthCheck.Path,
		HealthCheckIntervalSec: int64(app.HealthCheck.IntervalSec),
		HealthCheckTimeoutSec:  int64(app.HealthCheck.TimeoutSec),
		HealthCheckRetries:     int64(app.HealthCheck.Retries),
		RestartPolicy:          string(app.RestartPolicy),
		DesiredState:           string(app.DesiredState),
		ActiveDeploymentID:     nullString(app.ActiveDeploymentID),
		AutoDeploy:             boolToInt(app.AutoDeploy),
		KeepReleases:           int64(app.KeepReleases),
		IsDraft:                boolToInt(app.IsDraft),
		CreatedAt:              formatTime(app.CreatedAt),
		UpdatedAt:              formatTime(app.UpdatedAt),
	})
	if err != nil {
		return core.Application{}, mapSQLiteError(err)
	}
	return toCoreApplication(row)
}

func (s *Store) GetApplicationByID(ctx context.Context, id string) (core.Application, error) {
	row, err := s.q.GetApplicationByID(ctx, id)
	if err != nil {
		return core.Application{}, mapSQLiteError(err)
	}
	return toCoreApplication(row)
}

func (s *Store) GetApplicationByName(ctx context.Context, name string) (core.Application, error) {
	row, err := s.q.GetApplicationByName(ctx, name)
	if err != nil {
		return core.Application{}, mapSQLiteError(err)
	}
	return toCoreApplication(row)
}

func (s *Store) ListApplications(ctx context.Context) ([]core.Application, error) {
	rows, err := s.q.ListApplications(ctx)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	out := make([]core.Application, 0, len(rows))
	for _, r := range rows {
		app, err := toCoreApplication(r)
		if err != nil {
			return nil, err
		}
		out = append(out, app)
	}
	return out, nil
}

func (s *Store) UpdateApplication(ctx context.Context, app core.Application) (core.Application, error) {
	sourceType := string(app.SourceType)
	if sourceType == "" {
		sourceType = string(core.SourceGit)
	}
	row, err := s.q.UpdateApplication(ctx, sqlcgen.UpdateApplicationParams{
		Description:            app.Description,
		SourceType:             sourceType,
		LocalPath:              app.LocalPath,
		RepoUrl:                app.RepoURL,
		Branch:                 app.Branch,
		RuntimeType:            string(app.RuntimeType),
		RuntimeVersion:         app.RuntimeVersion,
		WorkingDir:             app.WorkingDir,
		InstallCmd:             app.InstallCmd,
		BuildCmd:               app.BuildCmd,
		StartCmd:               app.StartCmd,
		DeployStrategy:         string(app.DeployStrategy),
		DesiredPort:            int64(app.DesiredPort),
		HealthCheckPath:        app.HealthCheck.Path,
		HealthCheckIntervalSec: int64(app.HealthCheck.IntervalSec),
		HealthCheckTimeoutSec:  int64(app.HealthCheck.TimeoutSec),
		HealthCheckRetries:     int64(app.HealthCheck.Retries),
		RestartPolicy:          string(app.RestartPolicy),
		DesiredState:           string(app.DesiredState),
		ActiveDeploymentID:     nullString(app.ActiveDeploymentID),
		AutoDeploy:             boolToInt(app.AutoDeploy),
		KeepReleases:           int64(app.KeepReleases),
		IsDraft:                boolToInt(app.IsDraft),
		WatchPaths:             encodeWatchPaths(app.WatchPaths),
		UpdatedAt:              formatTime(app.UpdatedAt),
		ID:                     app.ID,
	})
	if err != nil {
		return core.Application{}, mapSQLiteError(err)
	}
	return toCoreApplication(row)
}

func (s *Store) DeleteApplication(ctx context.Context, id string) error {
	affected, err := s.q.DeleteApplication(ctx, id)
	if err != nil {
		return mapSQLiteError(err)
	}
	if affected == 0 {
		return core.ErrNotFound
	}
	return nil
}

func (s *Store) CountApplications(ctx context.Context) (int64, error) {
	count, err := s.q.CountApplications(ctx)
	if err != nil {
		return 0, mapSQLiteError(err)
	}
	return count, nil
}

func (s *Store) InsertAuditEvent(ctx context.Context, ev core.AuditEvent) error {
	meta := ev.MetadataJSON
	if meta == "" {
		meta = "{}"
	}
	err := s.q.InsertAuditEvent(ctx, sqlcgen.InsertAuditEventParams{
		ID:           ev.ID,
		Actor:        ev.Actor,
		Action:       ev.Action,
		ResourceType: ev.ResourceType,
		ResourceID:   ev.ResourceID,
		Outcome:      string(ev.Outcome),
		MetadataJson: meta,
		CreatedAt:    formatTime(ev.CreatedAt),
	})
	if err != nil {
		return mapSQLiteError(err)
	}
	return nil
}

func (s *Store) ListRecentAuditEvents(ctx context.Context, limit int64) ([]core.AuditEvent, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.q.ListRecentAuditEvents(ctx, limit)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	out := make([]core.AuditEvent, 0, len(rows))
	for _, r := range rows {
		ts, err := parseTime(r.CreatedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, core.AuditEvent{
			ID:           r.ID,
			Actor:        r.Actor,
			Action:       r.Action,
			ResourceType: r.ResourceType,
			ResourceID:   r.ResourceID,
			Outcome:      core.AuditOutcome(r.Outcome),
			MetadataJSON: r.MetadataJson,
			CreatedAt:    ts,
		})
	}
	return out, nil
}

func toCoreApplication(r sqlcgen.Application) (core.Application, error) {
	createdAt, err := parseTime(r.CreatedAt)
	if err != nil {
		return core.Application{}, err
	}
	updatedAt, err := parseTime(r.UpdatedAt)
	if err != nil {
		return core.Application{}, err
	}
	sourceType := core.SourceType(r.SourceType)
	if sourceType == "" {
		sourceType = core.SourceGit
	}
	watchPaths, err := decodeWatchPaths(r.WatchPaths)
	if err != nil {
		return core.Application{}, err
	}
	return core.Application{
		ID:             r.ID,
		Name:           r.Name,
		Description:    r.Description,
		SourceType:     sourceType,
		LocalPath:      r.LocalPath,
		RepoURL:        r.RepoUrl,
		Branch:         r.Branch,
		RuntimeType:    core.RuntimeType(r.RuntimeType),
		RuntimeVersion: r.RuntimeVersion,
		WorkingDir:     r.WorkingDir,
		InstallCmd:     r.InstallCmd,
		BuildCmd:       r.BuildCmd,
		StartCmd:       r.StartCmd,
		DeployStrategy: core.DeployStrategy(r.DeployStrategy),
		DesiredPort:    int(r.DesiredPort),
		HealthCheck: core.HealthCheckConfig{
			Path:        r.HealthCheckPath,
			IntervalSec: int(r.HealthCheckIntervalSec),
			TimeoutSec:  int(r.HealthCheckTimeoutSec),
			Retries:     int(r.HealthCheckRetries),
		},
		RestartPolicy:      core.RestartPolicy(r.RestartPolicy),
		DesiredState:       core.DesiredState(r.DesiredState),
		ActiveDeploymentID: r.ActiveDeploymentID.String,
		AutoDeploy:         r.AutoDeploy == 1,
		WatchPaths:         watchPaths,
		KeepReleases:       int(r.KeepReleases),
		IsDraft:            r.IsDraft == 1,
		AgentLogAccess:     r.AgentLogAccess == 1,
		CreatedAt:          createdAt,
		UpdatedAt:          updatedAt,
	}, nil
}

func encodeWatchPaths(paths []string) string {
	if len(paths) == 0 {
		return "[]"
	}
	b, err := json.Marshal(paths)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func decodeWatchPaths(raw string) ([]string, error) {
	if raw == "" || raw == "[]" {
		return nil, nil
	}
	var paths []string
	if err := json.Unmarshal([]byte(raw), &paths); err != nil {
		return nil, fmt.Errorf("decode watch_paths: %w", err)
	}
	return paths, nil
}

func mapSQLiteError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return core.ErrNotFound
	}
	msg := err.Error()
	if strings.Contains(msg, "UNIQUE constraint failed") {
		return fmt.Errorf("%w: %v", core.ErrAlreadyExists, err)
	}
	return err
}

func nullString(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

func boolToInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTime(raw string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse timestamp %q: %w", raw, err)
	}
	return t, nil
}
