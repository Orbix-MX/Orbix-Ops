package service

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

const (
	agentConnectedWindow = 5 * time.Minute
	agentSessionExpiry   = 30 * time.Minute

	// The client name and version come from the agent, so they are cut and the number of records
	// per token is limited. Read and MCP session counts are limited for the same reason.
	agentClientFieldBytes    = 100
	maxRawClientField        = 4 << 10
	maxAgentSessionsPerToken = 20
	maxMCPSessionsPerAgent   = 8
	maxAgentAppsRead         = 100
	maxAgentToolNames        = 16
)

// Causes of a cancelled agent read, available through context.Cause.
var (
	ErrAgentLogAccessDisabled = errors.New("agent log access disabled")
	ErrAgentTokenRevoked      = errors.New("agent token revoked")
	ErrAgentDisconnected      = errors.New("agent disconnected by an administrator")
	ErrAgentListenerStopped   = errors.New("agent listener stopped")
)

// AgentCall describes the agent behind one MCP request.
type AgentCall struct {
	TokenID       string
	TokenName     string
	ClientName    string // as sent by the agent; empty when it did not identify itself
	ClientVersion string
	RemoteAddr    string
	Tool          string // empty when the request is not a tool call
}

// AgentMCPSession is a protocol session. Only protocol versions with sessions have one.
type AgentMCPSession struct {
	ID    string
	Close func() // may block; the registry always calls it from its own goroutine
}

type agentKey struct {
	tokenID, clientName, clientVersion string
}

type agentRecord struct {
	key          agentKey
	session      core.AgentSession
	apps         map[string]struct{}
	mcp          []AgentMCPSession // least recently used first
	reads        map[*agentRead]struct{}
	hadMCPClosed bool
}

type agentRead struct {
	record *agentRecord
	appID  string
	follow bool
	cancel context.CancelCauseFunc
}

// AgentSessionRegistry keeps the agents seen by the MCP listener and their open reads in memory. It
// implements AgentAccessNotifier and AgentSessionManager.
type AgentSessionRegistry struct {
	now func() time.Time

	mu      sync.Mutex
	byID    map[string]*agentRecord
	byKey   map[agentKey]*agentRecord
	stopped bool
}

var (
	_ AgentAccessNotifier = (*AgentSessionRegistry)(nil)
	_ AgentSessionManager = (*AgentSessionRegistry)(nil)
)

// NewAgentSessionRegistry returns an empty registry. A nil now uses the system clock.
func NewAgentSessionRegistry(now func() time.Time) *AgentSessionRegistry {
	if now == nil {
		now = time.Now
	}
	return &AgentSessionRegistry{
		now:   now,
		byID:  make(map[string]*agentRecord),
		byKey: make(map[agentKey]*agentRecord),
	}
}

// Touch records activity and returns the ID of the agent session it belongs to.
func (r *AgentSessionRegistry) Touch(a AgentCall) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.expireLocked()
	return r.touchLocked(a).session.ID
}

// AttachMCPSession links a protocol session to its agent so that a disconnect also closes it.
func (r *AgentSessionRegistry) AttachMCPSession(a AgentCall, s AgentMCPSession) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		go s.Close()
		return
	}
	r.expireLocked()
	rec := r.touchLocked(a)
	rec.mcp = slices.DeleteFunc(rec.mcp, func(have AgentMCPSession) bool { return have.ID == s.ID })
	rec.mcp = append(rec.mcp, s)
	rec.session.MCPSessionID = s.ID
	if len(rec.mcp) > maxMCPSessionsPerAgent {
		go rec.mcp[0].Close()
		rec.mcp = slices.Delete(rec.mcp, 0, 1)
	}
}

// UseMCPSession marks a protocol session as the most recently used one of its agent.
func (r *AgentSessionRegistry) UseMCPSession(mcpSessionID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if rec, i := r.findMCPLocked(mcpSessionID); rec != nil {
		s := rec.mcp[i]
		rec.mcp = append(slices.Delete(rec.mcp, i, i+1), s)
		rec.session.MCPSessionID = s.ID
	}
}

// DetachMCPSession forgets a protocol session that ended by itself. When it was the last one, the
// agent said goodbye and its record goes away too.
func (r *AgentSessionRegistry) DetachMCPSession(mcpSessionID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, i := r.findMCPLocked(mcpSessionID)
	if rec == nil {
		return
	}
	rec.mcp = slices.Delete(rec.mcp, i, i+1)
	if len(rec.mcp) > 0 {
		rec.session.MCPSessionID = rec.mcp[len(rec.mcp)-1].ID
		return
	}
	rec.session.MCPSessionID = ""
	if len(rec.reads) == 0 {
		r.removeLocked(rec, nil)
	} else {
		rec.hadMCPClosed = true // removed when its last read ends
	}
}

func (r *AgentSessionRegistry) findMCPLocked(id string) (*agentRecord, int) {
	if id == "" {
		return nil, -1
	}
	for _, rec := range r.byID {
		if i := slices.IndexFunc(rec.mcp, func(s AgentMCPSession) bool { return s.ID == id }); i >= 0 {
			return rec, i
		}
	}
	return nil, -1
}

// BeginRead registers a read of an app before its access is checked, so that a withdrawal between
// the check and the read is never missed. The returned context ends when access to the app is
// disabled, the token is revoked or the agent is disconnected; context.Cause tells which. Callers
// must call done.
func (r *AgentSessionRegistry) BeginRead(ctx context.Context, sessionID, appID string, follow bool) (_ context.Context, done func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.byID[sessionID]
	if r.stopped || !ok {
		// The session was closed after this call started.
		cause := ErrAgentDisconnected
		if r.stopped {
			cause = ErrAgentListenerStopped
		}
		cancel(cause)
		return ctx, func() {}
	}
	read := &agentRead{record: rec, appID: appID, follow: follow, cancel: cancel}
	rec.reads[read] = struct{}{}
	return ctx, func() {
		cancel(nil)
		r.mu.Lock()
		defer r.mu.Unlock()
		if _, open := rec.reads[read]; !open {
			return
		}
		delete(rec.reads, read)
		if follow {
			rec.session.LastActivityAt = r.now() // a long wait counts as activity until it ends
		}
		if rec.hadMCPClosed && len(rec.reads) == 0 {
			r.removeLocked(rec, nil)
		}
	}
}

// RecordAppRead adds an app to the list shown to the administrator.
func (r *AgentSessionRegistry) RecordAppRead(sessionID, appName string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if rec, ok := r.byID[sessionID]; ok && len(rec.apps) < maxAgentAppsRead {
		rec.apps[appName] = struct{}{}
	}
}

// AgentLogAccessDisabled ends every open read of the app.
func (r *AgentSessionRegistry) AgentLogAccessDisabled(appID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, rec := range r.byID {
		for read := range rec.reads {
			if read.appID == appID {
				read.cancel(ErrAgentLogAccessDisabled)
			}
		}
	}
}

// AgentTokenRevoked ends every open read of the token and closes its sessions.
func (r *AgentSessionRegistry) AgentTokenRevoked(tokenID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, rec := range r.recordsLocked() {
		if rec.key.tokenID == tokenID {
			r.removeLocked(rec, ErrAgentTokenRevoked)
		}
	}
}

// ListAgentSessions returns the sessions that have not expired, most recent activity first.
func (r *AgentSessionRegistry) ListAgentSessions() []core.AgentSession {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.expireLocked()
	out := make([]core.AgentSession, 0, len(r.byID))
	for _, rec := range r.byID {
		out = append(out, r.snapshotLocked(rec))
	}
	slices.SortFunc(out, func(a, b core.AgentSession) int {
		if c := b.LastActivityAt.Compare(a.LastActivityAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// DisconnectAgentSession ends the open calls of a session and closes it. The agent can call again
// until its token is revoked.
func (r *AgentSessionRegistry) DisconnectAgentSession(id string) (core.AgentSession, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.expireLocked()
	rec, ok := r.byID[id]
	if !ok {
		return core.AgentSession{}, core.ErrNotFound
	}
	closed := r.snapshotLocked(rec)
	r.removeLocked(rec, ErrAgentDisconnected)
	return closed, nil
}

// Expire closes the sessions without activity for 30 minutes.
func (r *AgentSessionRegistry) Expire() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.expireLocked()
}

// Stop ends every read and session and rejects new ones.
func (r *AgentSessionRegistry) Stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopped = true
	for _, rec := range r.recordsLocked() {
		r.removeLocked(rec, ErrAgentListenerStopped)
	}
}

func (r *AgentSessionRegistry) recordsLocked() []*agentRecord {
	return slices.Collect(maps.Values(r.byID))
}

func (r *AgentSessionRegistry) touchLocked(a AgentCall) *agentRecord {
	now := r.now()
	key := agentKey{a.TokenID, clientField(a.ClientName), clientField(a.ClientVersion)}
	rec, ok := r.byKey[key]
	if !ok {
		r.makeRoomLocked(a.TokenID)
		rec = &agentRecord{
			key: key,
			session: core.AgentSession{
				ID:            uuid.NewString(),
				TokenID:       a.TokenID,
				ClientName:    key.clientName,
				ClientVersion: key.clientVersion,
				ConnectedAt:   now,
				CallsByTool:   make(map[string]int),
			},
			apps:  make(map[string]struct{}),
			reads: make(map[*agentRead]struct{}),
		}
		r.byKey[key] = rec
		r.byID[rec.session.ID] = rec
	}
	rec.hadMCPClosed = false
	rec.session.TokenName = a.TokenName
	rec.session.RemoteAddr = a.RemoteAddr
	rec.session.LastActivityAt = now
	if a.Tool != "" {
		if _, known := rec.session.CallsByTool[a.Tool]; known || len(rec.session.CallsByTool) < maxAgentToolNames {
			rec.session.CallsByTool[a.Tool]++
		}
	}
	return rec
}

// makeRoomLocked drops the least recently active record of a token that reached its limit,
// preferring records without open reads.
func (r *AgentSessionRegistry) makeRoomLocked(tokenID string) {
	var count int
	var victim *agentRecord
	for _, rec := range r.byID {
		if rec.key.tokenID != tokenID {
			continue
		}
		count++
		if victim == nil {
			victim = rec
			continue
		}
		idle, victimIdle := len(rec.reads) == 0, len(victim.reads) == 0
		if idle != victimIdle {
			if idle {
				victim = rec
			}
		} else if rec.session.LastActivityAt.Before(victim.session.LastActivityAt) {
			victim = rec
		}
	}
	if count >= maxAgentSessionsPerToken {
		r.removeLocked(victim, ErrAgentDisconnected)
	}
}

func (r *AgentSessionRegistry) expireLocked() {
	now := r.now()
	for _, rec := range r.recordsLocked() {
		if len(rec.reads) == 0 && now.Sub(rec.session.LastActivityAt) >= agentSessionExpiry {
			r.removeLocked(rec, nil)
		}
	}
}

func (r *AgentSessionRegistry) removeLocked(rec *agentRecord, cause error) {
	delete(r.byID, rec.session.ID)
	delete(r.byKey, rec.key)
	for read := range rec.reads {
		read.cancel(cause)
	}
	clear(rec.reads)
	for _, s := range rec.mcp {
		go s.Close()
	}
	rec.mcp = nil
}

func (r *AgentSessionRegistry) snapshotLocked(rec *agentRecord) core.AgentSession {
	s := rec.session
	s.CallsByTool = maps.Clone(rec.session.CallsByTool)
	s.AppsRead = slices.Sorted(maps.Keys(rec.apps))
	for read := range rec.reads {
		if read.follow {
			s.OpenFollows++
		}
	}
	s.Connected = s.OpenFollows > 0 || r.now().Sub(s.LastActivityAt) < agentConnectedWindow
	return s
}

// clientField makes a string sent by the agent safe to store and to print in a terminal: one line,
// without escape sequences, control characters or invisible Unicode, and of limited length.
func clientField(s string) string {
	if len(s) > maxRawClientField {
		s = s[:maxRawClientField]
	}
	s = strings.Join(strings.Fields(logs.CleanText(s)), " ")
	if len(s) <= agentClientFieldBytes {
		return s
	}
	cut := agentClientFieldBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
