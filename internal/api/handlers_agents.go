package api

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

func (s *AdminServer) handleSetAgentLogAccess(w http.ResponseWriter, r *http.Request) {
	var req contracts.AgentLogAccessRequest
	if err := decodeJSON(r, &req); err != nil || req.Enabled == nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "enabled is required and must be a boolean", "")
		return
	}
	app, err := s.apps.SetAgentLogAccess(r.Context(), actorFromRequest(r), chi.URLParam(r, "idOrName"), *req.Enabled)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.toApplicationDTO(app))
}
func (s *AdminServer) agentTokensAvailable(w http.ResponseWriter) bool {
	if s.agentTokens == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "agent token service unavailable", "")
		return false
	}
	return true
}
func agentTokenDTO(t core.AgentToken, names map[string]string) contracts.AgentTokenDTO {
	status := "active"
	if t.RevokedAt != nil {
		status = "revoked"
	} else if !time.Now().Before(t.ExpiresAt) {
		status = "expired"
	}
	apps := make([]string, 0, len(t.AppIDs))
	if !t.CoversAllApps() {
		for _, id := range t.AppIDs {
			name := names[id]
			if name == "" {
				name = id
			}
			apps = append(apps, name)
		}
	}
	scopes := append([]string{}, t.Scopes...)
	return contracts.AgentTokenDTO{ID: t.ID, Name: t.Name, Scopes: scopes, AllApps: t.CoversAllApps(), Apps: apps, Status: status, CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt, LastUsedAt: t.LastUsedAt, RevokedAt: t.RevokedAt}
}
func (s *AdminServer) handleListAgentTokens(w http.ResponseWriter, r *http.Request) {
	if !s.agentTokensAvailable(w) {
		return
	}
	tokens, err := s.agentTokens.List(r.Context())
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	apps, err := s.apps.List(r.Context())
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	names := map[string]string{}
	for _, app := range apps {
		names[app.ID] = app.Name
	}
	items := make([]contracts.AgentTokenDTO, 0, len(tokens))
	for _, t := range tokens {
		items = append(items, agentTokenDTO(t, names))
	}
	writeJSON(w, http.StatusOK, contracts.AgentTokenListResponse{Items: items, Total: len(items)})
}
func (s *AdminServer) handleCreateAgentToken(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.agentTokensAvailable(w) {
		return
	}
	var req contracts.CreateAgentTokenRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}
	t, raw, err := s.agentTokens.Create(r.Context(), actorFromRequest(r), req.Name, req.Apps, req.ExpiresInDays)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	names := map[string]string{}
	// Names are presentation only; creation already resolved every application through the service.
	for _, id := range t.AppIDs {
		if id != core.AgentAppsWildcard {
			if app, e := s.apps.Get(r.Context(), id); e == nil {
				names[id] = app.Name
			}
		}
	}
	writeJSON(w, http.StatusCreated, contracts.CreateAgentTokenResponse{Token: agentTokenDTO(t, names), Plaintext: raw})
}
func (s *AdminServer) handleRevokeAgentToken(w http.ResponseWriter, r *http.Request) {
	if !s.agentTokensAvailable(w) {
		return
	}
	if err := s.agentTokens.Revoke(r.Context(), actorFromRequest(r), chi.URLParam(r, "id")); err != nil {
		s.writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func (s *AdminServer) handleListAgentSessions(w http.ResponseWriter, r *http.Request) {
	out := contracts.AgentSessionListResponse{MCPEnabled: s.agentSessions != nil, Items: []contracts.AgentSessionDTO{}, Activity: []contracts.AgentActivityDTO{}}
	if s.agentTokens != nil {
		activity, err := s.agentTokens.Activity(r.Context())
		if err != nil {
			s.writeDomainError(w, err)
			return
		}
		for _, a := range activity {
			out.Activity = append(out.Activity, contracts.AgentActivityDTO{TokenID: a.TokenID, TokenName: a.TokenName, Calls: a.Calls, Entries: a.Entries, Apps: a.Apps, LastActivityAt: a.LastActivityAt})
		}
	}
	if s.agentSessions != nil {
		for _, a := range s.agentSessions.ListAgentSessions() {
			calls := a.CallsByTool
			if calls == nil {
				calls = map[string]int{}
			}
			out.Items = append(out.Items, contracts.AgentSessionDTO{ID: a.ID, TokenID: a.TokenID, TokenName: a.TokenName, ClientName: a.ClientName, ClientVersion: a.ClientVersion, RemoteAddr: a.RemoteAddr, Connected: a.Connected, ConnectedAt: a.ConnectedAt, LastActivityAt: a.LastActivityAt, CallsByTool: calls, AppsRead: append([]string{}, a.AppsRead...), OpenFollows: a.OpenFollows})
			if a.Connected {
				out.ConnectedCount++
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}
func (s *AdminServer) handleDisconnectAgentSession(w http.ResponseWriter, r *http.Request) {
	if s.agentSessions == nil {
		s.writeDomainError(w, core.ErrNotFound)
		return
	}
	a, err := s.agentSessions.DisconnectAgentSession(chi.URLParam(r, "id"))
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	s.apps.RecordAgentDisconnect(r.Context(), actorFromRequest(r), a.ID)
	w.WriteHeader(http.StatusNoContent)
}
