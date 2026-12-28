package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

// AgentTokenRepository keeps credential hashes separate from public token metadata.
type AgentTokenRepository interface {
	CreateAgentToken(context.Context, core.AgentToken, []byte) error
	GetAgentToken(context.Context, string) (core.AgentToken, []byte, error)
	ListAgentTokens(context.Context) ([]core.AgentToken, error)
	RevokeAgentToken(context.Context, string, time.Time) error
	TouchAgentToken(context.Context, string, time.Time) error
	ListAgentReadEvents(context.Context, time.Time) ([]core.AuditEvent, error)
}
type AgentTokenServiceConfig struct {
	Repo     AgentTokenRepository
	Apps     *ApplicationService
	Audit    AuditRecorder
	Notifier AgentAccessNotifier
	Logger   *slog.Logger
	Now      func() time.Time
}
type AgentTokenService struct{ AgentTokenServiceConfig }

func NewAgentTokenService(c AgentTokenServiceConfig) *AgentTokenService {
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Logger == nil {
		c.Logger = slog.Default()
	}
	return &AgentTokenService{c}
}

var errAgentToken = errors.New("invalid agent token")

func (s *AgentTokenService) Create(ctx context.Context, actor, name string, apps []string, days int) (core.AgentToken, string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return core.AgentToken{}, "", core.NewValidationError("name", "name is required")
	}
	if days == 0 {
		days = 90
	}
	if days < 1 || days > 365 {
		return core.AgentToken{}, "", core.NewValidationError("expires_in_days", "must be between 1 and 365")
	}
	if len(apps) == 0 {
		return core.AgentToken{}, "", core.NewValidationError("apps", "at least one application is required")
	}
	ids := make([]string, 0, len(apps))
	seen := map[string]bool{}
	for _, app := range apps {
		app = strings.TrimSpace(app)
		if app == "*" {
			if len(apps) != 1 {
				return core.AgentToken{}, "", core.NewValidationError("apps", "wildcard must be used alone")
			}
			ids = append(ids, app)
			break
		}
		resolved, err := s.Apps.Get(ctx, app)
		if err != nil {
			if errors.Is(err, core.ErrNotFound) {
				err = core.NewValidationError("apps", "unknown application")
			}
			return core.AgentToken{}, "", err
		}
		if !seen[resolved.ID] {
			ids = append(ids, resolved.ID)
			seen[resolved.ID] = true
		}
	}
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	id := make([]byte, 8)
	for i := range id {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return core.AgentToken{}, "", err
		}
		id[i] = alphabet[n.Int64()]
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return core.AgentToken{}, "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(secret)
	hash := sha256.Sum256([]byte(encoded))
	now := s.Now().UTC()
	token := core.AgentToken{ID: string(id), Name: name, Scopes: []string{core.ScopeLogsRead}, AppIDs: ids, CreatedAt: now, ExpiresAt: now.Add(time.Duration(days) * 24 * time.Hour)}
	if err := s.Repo.CreateAgentToken(ctx, token, hash[:]); err != nil {
		return core.AgentToken{}, "", err
	}
	s.audit(ctx, actor, core.AuditActionAgentTokenCreate, token)
	return token, "orbx_agt_" + token.ID + "_" + encoded, nil
}
func (s *AgentTokenService) List(ctx context.Context) ([]core.AgentToken, error) {
	return s.Repo.ListAgentTokens(ctx)
}
func (s *AgentTokenService) Revoke(ctx context.Context, actor, id string) error {
	token, _, err := s.Repo.GetAgentToken(ctx, id)
	if err != nil {
		return err
	}
	if err = s.Repo.RevokeAgentToken(ctx, id, s.Now().UTC()); err != nil {
		return err
	}
	// Before the audit, which may wait for the database: open reads must end at once.
	if s.Notifier != nil {
		s.Notifier.AgentTokenRevoked(id)
	}
	if token.RevokedAt == nil {
		s.audit(ctx, actor, core.AuditActionAgentTokenRevoke, token)
	}
	return nil
}
func (s *AgentTokenService) VerifyAgentToken(ctx context.Context, raw string) (core.AgentToken, error) {
	if len(raw) != 61 || !strings.HasPrefix(raw, "orbx_agt_") || raw[17] != '_' {
		return core.AgentToken{}, errAgentToken
	}
	for _, c := range raw[9:17] {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9') {
			return core.AgentToken{}, errAgentToken
		}
	}
	for _, c := range raw[18:] {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return core.AgentToken{}, errAgentToken
		}
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(raw[18:])
	if err != nil || len(decoded) != 32 {
		return core.AgentToken{}, errAgentToken
	}
	token, hash, err := s.Repo.GetAgentToken(ctx, raw[9:17])
	if err != nil {
		return core.AgentToken{}, errAgentToken
	}
	candidate := sha256.Sum256([]byte(raw[18:]))
	now := s.Now().UTC()
	if subtle.ConstantTimeCompare(candidate[:], hash) != 1 || !token.ActiveAt(now) || !token.HasScope(core.ScopeLogsRead) {
		return core.AgentToken{}, errAgentToken
	}
	if token.LastUsedAt == nil || now.Sub(*token.LastUsedAt) >= time.Minute {
		if err := s.Repo.TouchAgentToken(ctx, token.ID, now); err != nil {
			return core.AgentToken{}, errAgentToken
		}
		token.LastUsedAt = &now
	}
	return token, nil
}
func (s *AgentTokenService) audit(ctx context.Context, actor, action string, t core.AgentToken) {
	if s.Audit == nil {
		return
	}
	meta, _ := json.Marshal(map[string]string{"name": t.Name})
	if err := s.Audit.InsertAuditEvent(ctx, core.AuditEvent{ID: uuid.NewString(), Actor: actor, Action: action, ResourceType: "agent_token", ResourceID: t.ID, Outcome: core.AuditSuccess, MetadataJSON: string(meta), CreatedAt: s.Now().UTC()}); err != nil {
		s.Logger.Warn("failed to record agent audit", "action", action, "error", err)
	}
}

type AgentActivity struct {
	TokenID        string
	TokenName      string
	Calls          int
	Entries        int
	Apps           []string
	LastActivityAt time.Time
}

func (s *AgentTokenService) Activity(ctx context.Context) ([]AgentActivity, error) {
	events, err := s.Repo.ListAgentReadEvents(ctx, s.Now().UTC().Add(-24*time.Hour))
	if err != nil {
		return nil, err
	}
	groups := map[string]*AgentActivity{}
	apps := map[string]map[string]bool{}
	for _, ev := range events {
		var meta core.AgentReadAuditMeta
		if json.Unmarshal([]byte(ev.MetadataJSON), &meta) != nil || meta.TokenID == "" || meta.Calls < 0 || meta.Entries < 0 {
			continue
		}
		a := groups[meta.TokenID]
		if a == nil {
			a = &AgentActivity{TokenID: meta.TokenID, Apps: []string{}}
			groups[meta.TokenID] = a
			apps[meta.TokenID] = map[string]bool{}
		}
		a.Calls += meta.Calls
		a.Entries += meta.Entries
		if !ev.CreatedAt.Before(a.LastActivityAt) {
			a.LastActivityAt = ev.CreatedAt
			a.TokenName = meta.TokenName
		}
		if meta.App != "" && !apps[meta.TokenID][meta.App] {
			a.Apps = append(a.Apps, meta.App)
			apps[meta.TokenID][meta.App] = true
		}
	}
	out := make([]AgentActivity, 0, len(groups))
	for _, a := range groups {
		sort.Strings(a.Apps)
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TokenID < out[j].TokenID })
	return out, nil
}
