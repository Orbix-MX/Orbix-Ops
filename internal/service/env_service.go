package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

type EnvRepository interface {
	UpsertAppEnvVar(ctx context.Context, ev core.EnvVar) (core.EnvVar, error)
	ListAppEnvVars(ctx context.Context, appID string) ([]core.EnvVar, error)
	DeleteAppEnvVar(ctx context.Context, appID, key string) error
	UpsertSystemSecret(ctx context.Context, sec core.SystemSecret) (core.SystemSecret, error)
	GetSystemSecretByName(ctx context.Context, name string) (core.SystemSecret, error)
	DeleteSystemSecretByName(ctx context.Context, name string) error
}

type SecretCipher interface {
	Encrypt(plaintext string) (ciphertext, nonce []byte, keyVersion int, err error)
	Decrypt(ciphertext, nonce []byte) (string, error)
}

// EnvItemView is the API-safe representation of an environment variable.
// Secret values are never populated in Value.
type EnvItemView struct {
	Key       string
	Value     string
	IsSecret  bool
	UpdatedAt time.Time
}

type EnvService struct {
	apps   *ApplicationService
	repo   EnvRepository
	cipher SecretCipher
	audit  AuditRecorder
	logger *slog.Logger
}

func NewEnvService(apps *ApplicationService, repo EnvRepository, cipher SecretCipher, audit AuditRecorder, logger *slog.Logger) *EnvService {
	if logger == nil {
		logger = slog.Default()
	}
	return &EnvService{
		apps:   apps,
		repo:   repo,
		cipher: cipher,
		audit:  audit,
		logger: logger,
	}
}

func (s *EnvService) Set(ctx context.Context, actor, appIDOrName, key, value string, isSecret bool) (EnvItemView, error) {
	key = strings.TrimSpace(key)
	if err := core.ValidateEnvKey(key); err != nil {
		return EnvItemView{}, err
	}
	app, err := s.apps.Get(ctx, appIDOrName)
	if err != nil {
		return EnvItemView{}, err
	}

	ev := core.EnvVar{
		ID:        uuid.NewString(),
		AppID:     app.ID,
		Key:       key,
		IsSecret:  isSecret,
		UpdatedAt: time.Now().UTC(),
	}
	if isSecret {
		ct, nonce, kv, err := s.cipher.Encrypt(value)
		if err != nil {
			return EnvItemView{}, fmt.Errorf("encrypt secret %q: %w", key, err)
		}
		ev.Ciphertext = ct
		ev.Nonce = nonce
		ev.KeyVersion = kv
	} else {
		ev.ValuePlain = value
		ev.KeyVersion = 1
	}

	saved, err := s.repo.UpsertAppEnvVar(ctx, ev)
	if err != nil {
		return EnvItemView{}, err
	}

	s.recordAudit(ctx, actor, "env.set", app.ID, map[string]any{"key": key, "is_secret": isSecret})
	return toEnvView(saved), nil
}

func (s *EnvService) List(ctx context.Context, appIDOrName string) ([]EnvItemView, error) {
	app, err := s.apps.Get(ctx, appIDOrName)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ListAppEnvVars(ctx, app.ID)
	if err != nil {
		return nil, err
	}
	out := make([]EnvItemView, 0, len(rows))
	for _, r := range rows {
		out = append(out, toEnvView(r))
	}
	return out, nil
}

func (s *EnvService) Delete(ctx context.Context, actor, appIDOrName, key string) error {
	app, err := s.apps.Get(ctx, appIDOrName)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteAppEnvVar(ctx, app.ID, key); err != nil {
		return err
	}
	s.recordAudit(ctx, actor, "env.delete", app.ID, map[string]any{"key": key})
	return nil
}

// ResolveForProcess decrypts all app env vars/secrets strictly for process execution
// and returns the list of decrypted secret values so the log pipeline can redact them.
func (s *EnvService) ResolveForProcess(ctx context.Context, appID string) (map[string]string, []string, error) {
	rows, err := s.repo.ListAppEnvVars(ctx, appID)
	if err != nil {
		return nil, nil, err
	}
	envMap := make(map[string]string, len(rows))
	var secretValues []string
	for _, r := range rows {
		if r.IsSecret {
			plain, err := s.cipher.Decrypt(r.Ciphertext, r.Nonce)
			if err != nil {
				return nil, nil, fmt.Errorf("decrypt secret %q: %w", r.Key, err)
			}
			envMap[r.Key] = plain
			if len(plain) >= 4 {
				secretValues = append(secretValues, plain)
			}
		} else {
			envMap[r.Key] = r.ValuePlain
		}
	}
	return envMap, secretValues, nil
}

func (s *EnvService) SetSystemSecret(ctx context.Context, actor, name, scope, value string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return core.NewValidationError("name", "secret name is required")
	}
	ct, nonce, kv, err := s.cipher.Encrypt(value)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	_, err = s.repo.UpsertSystemSecret(ctx, core.SystemSecret{
		ID:         uuid.NewString(),
		Name:       name,
		Scope:      scope,
		Ciphertext: ct,
		Nonce:      nonce,
		KeyVersion: kv,
		CreatedAt:  now,
		UpdatedAt:  now,
	})
	if err != nil {
		return err
	}
	s.recordAudit(ctx, actor, "system_secret.set", name, map[string]any{"scope": scope})
	return nil
}

func (s *EnvService) GetSystemSecret(ctx context.Context, name string) (string, error) {
	sec, err := s.repo.GetSystemSecretByName(ctx, name)
	if err != nil {
		return "", err
	}
	return s.cipher.Decrypt(sec.Ciphertext, sec.Nonce)
}

func (s *EnvService) DeleteSystemSecret(ctx context.Context, actor, name string) error {
	if err := s.repo.DeleteSystemSecretByName(ctx, name); err != nil {
		return err
	}
	s.recordAudit(ctx, actor, "system_secret.delete", name, map[string]any{})
	return nil
}

func (s *EnvService) HasSystemSecret(ctx context.Context, name string) bool {
	_, err := s.repo.GetSystemSecretByName(ctx, name)
	return err == nil
}

func appGitTokenKey(appID string) string {
	return "git_token:" + appID
}

// SetAppGitToken encrypts and stores a per-application Git PAT (Azure DevOps, GitHub, GitLab).
func (s *EnvService) SetAppGitToken(ctx context.Context, actor, appIDOrName, token string) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return core.NewValidationError("token", "git token is required")
	}
	app, err := s.apps.Get(ctx, appIDOrName)
	if err != nil {
		return err
	}
	if app.IsLocalSource() {
		return core.NewValidationError("source_type", "git credentials are not supported for local folder applications")
	}
	return s.SetSystemSecret(ctx, actor, appGitTokenKey(app.ID), "git", token)
}

// HasAppGitToken reports whether a per-application Git PAT is stored (never returns plaintext).
func (s *EnvService) HasAppGitToken(ctx context.Context, appIDOrName string) (bool, error) {
	app, err := s.apps.Get(ctx, appIDOrName)
	if err != nil {
		return false, err
	}
	if app.IsLocalSource() {
		return false, nil
	}
	if _, err := s.repo.GetSystemSecretByName(ctx, appGitTokenKey(app.ID)); err != nil {
		return false, nil
	}
	return true, nil
}

func (s *EnvService) DeleteAppGitToken(ctx context.Context, actor, appIDOrName string) error {
	app, err := s.apps.Get(ctx, appIDOrName)
	if err != nil {
		return err
	}
	if app.IsLocalSource() {
		return core.NewValidationError("source_type", "git credentials are not supported for local folder applications")
	}
	if err := s.repo.DeleteSystemSecretByName(ctx, appGitTokenKey(app.ID)); err != nil {
		return err
	}
	s.recordAudit(ctx, actor, "git_token.delete", app.ID, map[string]any{"app": app.Name})
	return nil
}

// ResolveGitToken looks up a per-app Git PAT first, then falls back to global git_token / github_token.
func (s *EnvService) ResolveGitToken(ctx context.Context, appID string) string {
	for _, key := range []string{appGitTokenKey(appID), "git_token", "github_token"} {
		if tok, err := s.GetSystemSecret(ctx, key); err == nil && tok != "" {
			return tok
		}
	}
	return ""
}

func toEnvView(ev core.EnvVar) EnvItemView {
	val := ev.ValuePlain
	if ev.IsSecret {
		val = ""
	}
	return EnvItemView{
		Key:       ev.Key,
		Value:     val,
		IsSecret:  ev.IsSecret,
		UpdatedAt: ev.UpdatedAt,
	}
}

func (s *EnvService) recordAudit(ctx context.Context, actor, action, resourceID string, meta map[string]any) {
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
		ResourceType: "env",
		ResourceID:   resourceID,
		Outcome:      core.AuditSuccess,
		MetadataJSON: string(raw),
		CreatedAt:    time.Now().UTC(),
	})
}
