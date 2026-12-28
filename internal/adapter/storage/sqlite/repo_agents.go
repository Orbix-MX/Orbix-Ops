package sqlite

import (
	"context"
	"encoding/json"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite/sqlcgen"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

func (s *Store) SetAgentLogAccess(ctx context.Context, id string, enabled bool) (core.Application, error) {
	row, err := s.q.SetAgentLogAccess(ctx, sqlcgen.SetAgentLogAccessParams{ID: id, AgentLogAccess: boolToInt(enabled), UpdatedAt: formatTime(time.Now())})
	if err != nil {
		return core.Application{}, mapSQLiteError(err)
	}
	return toCoreApplication(row)
}
func (s *Store) CreateAgentToken(ctx context.Context, t core.AgentToken, hash []byte) error {
	scopes, _ := json.Marshal(t.Scopes)
	apps, _ := json.Marshal(t.AppIDs)
	_, err := s.q.CreateAgentToken(ctx, sqlcgen.CreateAgentTokenParams{ID: t.ID, Name: t.Name, TokenHash: hash, Scopes: string(scopes), AppIds: string(apps), CreatedAt: formatTime(t.CreatedAt), ExpiresAt: formatTime(t.ExpiresAt)})
	if err != nil {
		return mapSQLiteError(err)
	}
	return nil
}
func decodeAgentToken(r sqlcgen.AgentToken) (core.AgentToken, error) {
	t := core.AgentToken{ID: r.ID, Name: r.Name, Scopes: []string{}, AppIDs: []string{}}
	if err := json.Unmarshal([]byte(r.Scopes), &t.Scopes); err != nil {
		return t, err
	}
	if err := json.Unmarshal([]byte(r.AppIds), &t.AppIDs); err != nil {
		return t, err
	}
	var err error
	t.CreatedAt, err = parseTime(r.CreatedAt)
	if err != nil {
		return t, err
	}
	t.ExpiresAt, err = parseTime(r.ExpiresAt)
	if err != nil {
		return t, err
	}
	if r.LastUsedAt.Valid {
		v, e := parseTime(r.LastUsedAt.String)
		if e != nil {
			return t, e
		}
		t.LastUsedAt = &v
	}
	if r.RevokedAt.Valid {
		v, e := parseTime(r.RevokedAt.String)
		if e != nil {
			return t, e
		}
		t.RevokedAt = &v
	}
	return t, nil
}
func (s *Store) GetAgentToken(ctx context.Context, id string) (core.AgentToken, []byte, error) {
	r, err := s.q.GetAgentToken(ctx, id)
	if err != nil {
		return core.AgentToken{}, nil, mapSQLiteError(err)
	}
	t, err := decodeAgentToken(r)
	return t, r.TokenHash, err
}
func (s *Store) ListAgentTokens(ctx context.Context) ([]core.AgentToken, error) {
	rows, err := s.q.ListAgentTokens(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]core.AgentToken, 0, len(rows))
	for _, r := range rows {
		t, err := decodeAgentToken(r)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}
func (s *Store) RevokeAgentToken(ctx context.Context, id string, now time.Time) error {
	return s.q.RevokeAgentToken(ctx, sqlcgen.RevokeAgentTokenParams{ID: id, RevokedAt: nullString(formatTime(now))})
}
func (s *Store) TouchAgentToken(ctx context.Context, id string, now time.Time) error {
	return s.q.TouchAgentToken(ctx, sqlcgen.TouchAgentTokenParams{ID: id, LastUsedAt: nullString(formatTime(now)), LastUsedAt_2: nullString(formatTime(now.Add(-time.Minute)))})
}
func (s *Store) ListAgentReadEvents(ctx context.Context, since time.Time) ([]core.AuditEvent, error) {
	rows, err := s.q.ListAgentReadEvents(ctx, formatTime(since))
	if err != nil {
		return nil, err
	}
	out := make([]core.AuditEvent, 0, len(rows))
	for _, r := range rows {
		at, err := parseTime(r.CreatedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, core.AuditEvent{Action: core.AuditActionAgentRead, MetadataJSON: r.MetadataJson, CreatedAt: at})
	}
	return out, nil
}
