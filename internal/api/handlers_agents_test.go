package api_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite"
	"github.com/orbix-deploy/orbix-deploy/internal/api"
	"github.com/orbix-deploy/orbix-deploy/internal/config"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
	"github.com/orbix-deploy/orbix-deploy/pkg/contracts"
)

type testAgentSessions struct{ disconnected string }

func (m *testAgentSessions) ListAgentSessions() []core.AgentSession {
	return []core.AgentSession{{ID: "session", TokenID: "token", Connected: true}}
}
func (m *testAgentSessions) DisconnectAgentSession(id string) (core.AgentSession, error) {
	if id != "session" {
		return core.AgentSession{}, core.ErrNotFound
	}
	m.disconnected = id
	return core.AgentSession{ID: id}, nil
}
func TestAgentAdminHandlersAndWebCSRF(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "http.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := sqlite.NewStore(db)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	apps := service.NewApplicationService(store, store, logger)
	app, err := apps.Create(ctx, "test", core.Application{Name: "demo", IsDraft: true})
	if err != nil {
		t.Fatal(err)
	}
	tokens := service.NewAgentTokenService(service.AgentTokenServiceConfig{Repo: store, Apps: apps, Audit: store, Logger: logger})
	sessions := &testAgentSessions{}
	deps := api.AdminServerDeps{AdminToken: "test-admin", Apps: apps, AgentTokens: tokens, AgentSessions: sessions, Logger: logger}
	admin := api.NewAdminServer(deps)
	call := func(h http.Handler, method, path, body string, auth bool, cookie *http.Cookie, csrf string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if auth {
			req.Header.Set("Authorization", "Bearer test-admin")
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if csrf != "" {
			req.Header.Set("X-Orbix-CSRF", csrf)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for _, route := range []struct{ method, path, body string }{{"GET", "/api/v1/agent-tokens", ""}, {"POST", "/api/v1/agent-tokens", "{}"}, {"DELETE", "/api/v1/agent-tokens/any", ""}, {"GET", "/api/v1/agent-sessions", ""}, {"DELETE", "/api/v1/agent-sessions/session", ""}, {"PUT", "/api/v1/apps/demo/agent-log-access", `{"enabled":true}`}} {
		if rec := call(admin.Handler(), route.method, route.path, route.body, false, nil, ""); rec.Code != 401 {
			t.Fatalf("unauthenticated %s %s: %d", route.method, route.path, rec.Code)
		}
	}
	for _, body := range []string{`{}`, `{"enabled":null}`, `{"enabled":"true"}`} {
		if rec := call(admin.Handler(), "PUT", "/api/v1/apps/demo/agent-log-access", body, true, nil, ""); rec.Code != 400 {
			t.Fatal("missing or invalid enabled accepted", rec.Code)
		}
	}
	if rec := call(admin.Handler(), "PUT", "/api/v1/apps/demo/agent-log-access", `{"enabled":true}`, true, nil, ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"agent_log_access":true`) {
		t.Fatal("enable failed", rec.Code)
	}
	created := call(admin.Handler(), "POST", "/api/v1/agent-tokens", `{"name":"reader","apps":["demo"]}`, true, nil, "")
	if created.Code != 201 || created.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("create failed", created.Code)
	}
	var token contracts.CreateAgentTokenResponse
	if err := json.Unmarshal(created.Body.Bytes(), &token); err != nil {
		t.Fatal(err)
	}
	if token.Token.Apps[0] != app.Name || token.Plaintext == "" {
		t.Fatal("invalid create response")
	}
	listed := call(admin.Handler(), "GET", "/api/v1/agent-tokens", "", true, nil, "")
	if listed.Code != 200 || strings.Contains(listed.Body.String(), token.Plaintext) || strings.Contains(listed.Body.String(), "token_hash") || strings.Contains(listed.Body.String(), "plaintext") {
		t.Fatal("unsafe list response")
	}
	now := time.Now().UTC().Truncate(time.Second)
	for i, meta := range []string{`{"token_id":"token","token_name":"reader","app":"demo","calls":2,"entries":3}`, `{"token_id":"token","token_name":"reader","app":"other","calls":4,"entries":8}`, `broken`, `{"token_id":"old","calls":99,"entries":99}`} {
		at := now
		if i == 3 {
			at = now.Add(-25 * time.Hour)
		}
		if err := store.InsertAuditEvent(ctx, core.AuditEvent{ID: []string{"a", "b", "c", "d"}[i], Actor: "agent:token", Action: core.AuditActionAgentRead, ResourceType: "application", ResourceID: app.ID, Outcome: core.AuditSuccess, MetadataJSON: meta, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	checkActivity := func(h http.Handler, enabled bool) {
		t.Helper()
		rec := call(h, "GET", "/api/v1/agent-sessions", "", true, nil, "")
		if rec.Code != 200 {
			t.Fatal("sessions failed", rec.Code)
		}
		var out contracts.AgentSessionListResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if out.MCPEnabled != enabled || out.Items == nil || len(out.Activity) != 1 || out.Activity[0].Calls != 6 || out.Activity[0].Entries != 11 || len(out.Activity[0].Apps) != 2 {
			t.Fatal("invalid activity aggregation")
		}
		if enabled && (out.ConnectedCount != 1 || out.Items[0].AppsRead == nil || out.Items[0].CallsByTool == nil) {
			t.Fatal("null session collections")
		}
	}
	checkActivity(admin.Handler(), true)
	deps.AgentSessions = nil
	checkActivity(api.NewAdminServer(deps).Handler(), false)
	if rec := call(admin.Handler(), "DELETE", "/api/v1/agent-sessions/session", "", true, nil, ""); rec.Code != 204 || sessions.disconnected != "session" {
		t.Fatal("disconnect failed", rec.Code)
	}
	for _, status := range []int{204, 204} {
		if rec := call(admin.Handler(), "DELETE", "/api/v1/agent-tokens/"+token.Token.ID, "", true, nil, ""); rec.Code != status {
			t.Fatal("revoke failed", rec.Code)
		}
	}
	if rec := call(admin.Handler(), "DELETE", "/api/v1/agent-tokens/missing", "", true, nil, ""); rec.Code != 404 {
		t.Fatal("unknown revoke", rec.Code)
	}
	audit, err := store.ListRecentAuditEvents(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]bool{}
	for _, e := range audit {
		actions[e.Action] = true
		if strings.Contains(e.MetadataJSON, token.Plaintext) {
			t.Fatal("secret audited")
		}
	}
	for _, action := range []string{core.AuditActionAgentDisconnect, core.AuditActionAgentTokenCreate, core.AuditActionAgentTokenRevoke, core.AuditActionAgentLogAccessEnable} {
		if !actions[action] {
			t.Fatal("missing audit", action)
		}
	}
	hash, err := config.HashPassword("test-web-password")
	if err != nil {
		t.Fatal(err)
	}
	web := api.NewWebServer(api.WebServerConfig{Admin: admin, Username: "admin", PasswordHash: hash, Logger: logger})
	login := call(web.Handler(), "POST", "/api/web/auth/login", `{"username":"admin","password":"test-web-password"}`, false, nil, "")
	if login.Code != 200 {
		t.Fatal("web login", login.Code)
	}
	cookie := login.Result().Cookies()[0]
	var session struct {
		CSRFToken string `json:"csrf_token"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &session); err != nil {
		t.Fatal(err)
	}
	for _, route := range []struct{ method, path, body string }{{"PUT", "/api/v1/apps/demo/agent-log-access", `{"enabled":false}`}, {"POST", "/api/v1/agent-tokens", `{"name":"web","apps":["*"]}`}, {"DELETE", "/api/v1/agent-tokens/" + token.Token.ID, ""}, {"DELETE", "/api/v1/agent-sessions/session", ""}} {
		if rec := call(web.Handler(), route.method, route.path, route.body, false, cookie, ""); rec.Code != 403 {
			t.Fatal("missing CSRF accepted", route.path, rec.Code)
		}
		if rec := call(web.Handler(), route.method, route.path, route.body, false, cookie, session.CSRFToken); rec.Code >= 300 {
			t.Fatal("valid CSRF rejected", route.path, rec.Code)
		}
	}
	for _, path := range []string{"/api/v1/agent-tokens", "/api/v1/agent-sessions"} {
		if rec := call(web.Handler(), "GET", path, "", false, cookie, ""); rec.Code != 200 {
			t.Fatal("web GET", path, rec.Code)
		}
	}
}
