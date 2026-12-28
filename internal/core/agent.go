package core

import "time"

// ScopeLogsRead is the only agent token scope accepted today.
const ScopeLogsRead = "logs:read"

// AgentAppsWildcard in AgentToken.AppIDs covers every app whose AgentLogAccess flag is on.
const AgentAppsWildcard = "*"

const (
	AgentTokenDefaultTTL = 90 * 24 * time.Hour
	AgentTokenMaxTTL     = 365 * 24 * time.Hour
)

// Audit vocabulary shared by the writer (MCP listener) and the reader (agent activity view).
// Read events use Actor = AuditActorAgentPrefix + token ID, ResourceType "application",
// ResourceID = app ID (empty for list_log_apps) and AgentReadAuditMeta as metadata.
const (
	AuditActionAgentLogAccessEnable  = "app.agent_log_access.enable"
	AuditActionAgentLogAccessDisable = "app.agent_log_access.disable"
	AuditActionAgentTokenCreate      = "agent_token.create"
	AuditActionAgentTokenRevoke      = "agent_token.revoke"
	AuditActionAgentDisconnect       = "agent_session.disconnect"
	AuditActionAgentRead             = "mcp.read"
	AuditActorAgentPrefix            = "agent:"
)

// AgentReadAuditMeta is the JSON metadata of an AuditActionAgentRead event. It never holds log content.
type AgentReadAuditMeta struct {
	TokenID   string `json:"token_id"`
	TokenName string `json:"token_name"`
	Tool      string `json:"tool"`
	App       string `json:"app,omitempty"`
	Calls     int    `json:"calls"`
	Entries   int    `json:"entries"`
}

// AgentToken is a credential for the read-only MCP listener. The secret is never part of it.
type AgentToken struct {
	ID         string // 8-character public identifier
	Name       string
	Scopes     []string
	AppIDs     []string // application IDs, or exactly [AgentAppsWildcard]
	CreatedAt  time.Time
	ExpiresAt  time.Time
	LastUsedAt *time.Time
	RevokedAt  *time.Time
}

// CoversAllApps reports whether the token was issued for every flagged app.
func (t AgentToken) CoversAllApps() bool {
	return len(t.AppIDs) == 1 && t.AppIDs[0] == AgentAppsWildcard
}

// NamesApp reports whether the token lists appID explicitly (the wildcard does not name apps).
func (t AgentToken) NamesApp(appID string) bool {
	if appID == "" || appID == AgentAppsWildcard {
		return false
	}
	for _, id := range t.AppIDs {
		if id == appID {
			return true
		}
	}
	return false
}

func (t AgentToken) HasScope(scope string) bool {
	for _, s := range t.Scopes {
		if s == scope {
			return true
		}
	}
	return false
}

// ActiveAt reports whether the token is neither revoked nor expired at now.
func (t AgentToken) ActiveAt(now time.Time) bool {
	return t.RevokedAt == nil && now.Before(t.ExpiresAt)
}

// CanReadLogs is the effective access rule: token coverage AND the per-app flag.
func (t AgentToken) CanReadLogs(app Application) bool {
	return app.AgentLogAccess && t.HasScope(ScopeLogsRead) && (t.CoversAllApps() || t.NamesApp(app.ID))
}

// AgentSession is the in-memory activity record of one connected agent (token + client).
type AgentSession struct {
	ID             string // assigned by orbixd, not the MCP session ID
	TokenID        string
	TokenName      string
	ClientName     string // empty when the agent did not send clientInfo
	ClientVersion  string
	RemoteAddr     string
	MCPSessionID   string // empty for sessionless protocol versions
	ConnectedAt    time.Time
	LastActivityAt time.Time
	CallsByTool    map[string]int
	AppsRead       []string // application names
	OpenFollows    int
	Connected      bool // activity in the last 5 minutes or an open follow
}
