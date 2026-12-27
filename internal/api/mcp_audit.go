package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
)

const (
	mcpAuditGroupWindow = time.Minute
	mcpAuditTimeout     = 5 * time.Second
)

// mcpAuditor records what agents read, never the content. follow_logs calls are grouped per minute,
// token and app so that a live follow does not fill the audit table.
type mcpAuditor struct {
	repo   service.AuditRecorder
	logger *slog.Logger
	now    func() time.Time

	mu     sync.Mutex
	groups map[mcpAuditKey]*mcpAuditGroup
	closed bool
}

type mcpAuditKey struct{ tokenID, appID string }

type mcpAuditGroup struct {
	started time.Time
	last    time.Time
	meta    core.AgentReadAuditMeta
}

func newMCPAuditor(repo service.AuditRecorder, logger *slog.Logger, now func() time.Time) *mcpAuditor {
	return &mcpAuditor{repo: repo, logger: logger, now: now, groups: make(map[mcpAuditKey]*mcpAuditGroup)}
}

// read records one finished call. app is the zero value for list_log_apps.
func (a *mcpAuditor) read(ctx context.Context, token core.AgentToken, tool string, app core.Application, entries int) {
	meta := core.AgentReadAuditMeta{TokenID: token.ID, TokenName: token.Name, Tool: tool, App: app.Name, Calls: 1, Entries: entries}
	now := a.now()
	if tool != mcpToolFollowLogs {
		a.insert(ctx, app.ID, meta, now)
		return
	}

	key := mcpAuditKey{token.ID, app.ID}
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		a.insert(ctx, app.ID, meta, now)
		return
	}
	group := a.groups[key]
	var due *mcpAuditGroup
	if group != nil && now.Sub(group.started) >= mcpAuditGroupWindow {
		due, group = group, nil
	}
	if group == nil {
		a.groups[key] = &mcpAuditGroup{started: now, last: now, meta: meta}
	} else {
		group.last = now
		group.meta.Calls++
		group.meta.Entries += entries
	}
	a.mu.Unlock()
	if due != nil {
		a.insert(ctx, app.ID, due.meta, due.last)
	}
}

// flushDue writes the groups that completed their minute.
func (a *mcpAuditor) flushDue(ctx context.Context) {
	now := a.now()
	a.flush(ctx, func(g *mcpAuditGroup) bool { return now.Sub(g.started) >= mcpAuditGroupWindow }, false)
}

// close writes every pending group. Later follow reads are recorded one by one.
func (a *mcpAuditor) close(ctx context.Context) {
	a.flush(ctx, func(*mcpAuditGroup) bool { return true }, true)
}

func (a *mcpAuditor) flush(ctx context.Context, due func(*mcpAuditGroup) bool, closing bool) {
	pending := make(map[mcpAuditKey]*mcpAuditGroup)
	a.mu.Lock()
	a.closed = a.closed || closing
	for key, g := range a.groups {
		if due(g) {
			pending[key] = g
			delete(a.groups, key)
		}
	}
	a.mu.Unlock()
	for key, g := range pending {
		a.insert(ctx, key.appID, g.meta, g.last)
	}
}

func (a *mcpAuditor) insert(ctx context.Context, appID string, meta core.AgentReadAuditMeta, at time.Time) {
	raw, err := json.Marshal(meta)
	if err == nil {
		// The read already happened: record it even if the agent has just gone away.
		insertCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mcpAuditTimeout)
		defer cancel()
		err = a.repo.InsertAuditEvent(insertCtx, core.AuditEvent{
			ID:           uuid.NewString(),
			Actor:        core.AuditActorAgentPrefix + meta.TokenID,
			Action:       core.AuditActionAgentRead,
			ResourceType: "application",
			ResourceID:   appID,
			Outcome:      core.AuditSuccess,
			MetadataJSON: string(raw),
			CreatedAt:    at.UTC(),
		})
	}
	if err != nil {
		a.logger.Warn("failed to record mcp audit event", slog.String("tool", meta.Tool), slog.String("error", err.Error()))
	}
}
