package sqlite

import (
	"context"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite/sqlcgen"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

func (s *Store) UpsertAppEnvVar(ctx context.Context, ev core.EnvVar) (core.EnvVar, error) {
	row, err := s.q.UpsertAppEnvVar(ctx, sqlcgen.UpsertAppEnvVarParams{
		ID:              ev.ID,
		AppID:           ev.AppID,
		Key:             ev.Key,
		ValuePlain:      ev.ValuePlain,
		ValueCiphertext: ev.Ciphertext,
		ValueNonce:      ev.Nonce,
		IsSecret:        boolToInt(ev.IsSecret),
		KeyVersion:      int64(ev.KeyVersion),
		UpdatedAt:       formatTime(ev.UpdatedAt),
	})
	if err != nil {
		return core.EnvVar{}, mapSQLiteError(err)
	}
	return toCoreEnvVar(row)
}

func (s *Store) ListAppEnvVars(ctx context.Context, appID string) ([]core.EnvVar, error) {
	rows, err := s.q.ListAppEnvVars(ctx, appID)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	out := make([]core.EnvVar, 0, len(rows))
	for _, r := range rows {
		ev, err := toCoreEnvVar(r)
		if err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, nil
}

func (s *Store) DeleteAppEnvVar(ctx context.Context, appID, key string) error {
	affected, err := s.q.DeleteAppEnvVar(ctx, sqlcgen.DeleteAppEnvVarParams{
		AppID: appID,
		Key:   key,
	})
	if err != nil {
		return mapSQLiteError(err)
	}
	if affected == 0 {
		return core.ErrNotFound
	}
	return nil
}

func (s *Store) UpsertSystemSecret(ctx context.Context, sec core.SystemSecret) (core.SystemSecret, error) {
	row, err := s.q.UpsertSystemSecret(ctx, sqlcgen.UpsertSystemSecretParams{
		ID:              sec.ID,
		Name:            sec.Name,
		Scope:           sec.Scope,
		ValueCiphertext: sec.Ciphertext,
		ValueNonce:      sec.Nonce,
		KeyVersion:      int64(sec.KeyVersion),
		CreatedAt:       formatTime(sec.CreatedAt),
		UpdatedAt:       formatTime(sec.UpdatedAt),
	})
	if err != nil {
		return core.SystemSecret{}, mapSQLiteError(err)
	}
	return toCoreSystemSecret(row)
}

func (s *Store) GetSystemSecretByName(ctx context.Context, name string) (core.SystemSecret, error) {
	row, err := s.q.GetSystemSecretByName(ctx, name)
	if err != nil {
		return core.SystemSecret{}, mapSQLiteError(err)
	}
	return toCoreSystemSecret(row)
}

func (s *Store) DeleteSystemSecretByName(ctx context.Context, name string) error {
	affected, err := s.q.DeleteSystemSecretByName(ctx, name)
	if err != nil {
		return mapSQLiteError(err)
	}
	if affected == 0 {
		return core.ErrNotFound
	}
	return nil
}

func toCoreEnvVar(r sqlcgen.ApplicationEnvVar) (core.EnvVar, error) {
	ts, err := parseTime(r.UpdatedAt)
	if err != nil {
		return core.EnvVar{}, err
	}
	return core.EnvVar{
		ID:         r.ID,
		AppID:      r.AppID,
		Key:        r.Key,
		ValuePlain: r.ValuePlain,
		Ciphertext: r.ValueCiphertext,
		Nonce:      r.ValueNonce,
		IsSecret:   r.IsSecret == 1,
		KeyVersion: int(r.KeyVersion),
		UpdatedAt:  ts,
	}, nil
}

func toCoreSystemSecret(r sqlcgen.Secret) (core.SystemSecret, error) {
	createdAt, err := parseTime(r.CreatedAt)
	if err != nil {
		return core.SystemSecret{}, err
	}
	updatedAt, err := parseTime(r.UpdatedAt)
	if err != nil {
		return core.SystemSecret{}, err
	}
	return core.SystemSecret{
		ID:         r.ID,
		Name:       r.Name,
		Scope:      r.Scope,
		Ciphertext: r.ValueCiphertext,
		Nonce:      r.ValueNonce,
		KeyVersion: int(r.KeyVersion),
		CreatedAt:  createdAt,
		UpdatedAt:  updatedAt,
	}, nil
}
