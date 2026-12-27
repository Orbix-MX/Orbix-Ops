package service

import (
	"context"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

// AgentAccessNotifier is told when agent access is withdrawn so open MCP reads end at once.
// Services call it after the change is persisted. Implementations must not block.
type AgentAccessNotifier interface {
	AgentLogAccessDisabled(appID string)
	AgentTokenRevoked(tokenID string)
}

// AgentSessionManager exposes connected agents to the admin surface. A nil manager means the
// MCP listener is disabled.
type AgentSessionManager interface {
	ListAgentSessions() []core.AgentSession
	// DisconnectAgentSession cancels the open calls of a session and closes its MCP session, if
	// any. It returns the record it closed, or core.ErrNotFound.
	DisconnectAgentSession(id string) (core.AgentSession, error)
}

// AgentTokenVerifier authenticates a raw bearer token. Any failure (malformed, unknown,
// revoked, expired, storage error) returns an error and must deny access.
type AgentTokenVerifier interface {
	VerifyAgentToken(ctx context.Context, raw string) (core.AgentToken, error)
}
