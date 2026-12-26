package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite"
	"github.com/orbix-deploy/orbix-deploy/internal/api"
	"github.com/orbix-deploy/orbix-deploy/internal/config"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
	"github.com/orbix-deploy/orbix-deploy/internal/webui"
)

func setupTestWebServer(t *testing.T, allowedHosts []string, nowFn func() time.Time) (*api.WebServer, string) {
	t.Helper()
	webSrv, password, _ := setupTestWebServerWithLogs(t, allowedHosts, nowFn)
	return webSrv, password
}

func setupTestWebServerWithLogs(t *testing.T, allowedHosts []string, nowFn func() time.Time) (*api.WebServer, string, *logs.Manager) {
	t.Helper()
	ctx := context.Background()
	tmpDir := t.TempDir()
	db, err := sqlite.Open(ctx, filepath.Join(tmpDir, "orbix.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	store := sqlite.NewStore(db)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	logMgr := logs.NewManager(filepath.Join(tmpDir, "logs"), 0, 0)
	appSvc := service.NewApplicationService(store, store, logger)
	sysSvc := service.NewSystemService(store, tmpDir, "127.0.0.1:9090")

	adminSrv := api.NewAdminServer(api.AdminServerDeps{
		AdminToken: "admin-loopback-token",
		Apps:       appSvc,
		System:     sysSvc,
		Logs:       logMgr,
		Logger:     logger,
	})

	password := "vps-admin-secret-2026"
	hash, err := config.HashPassword(password)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}

	fakeFS := fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte("<!doctype html><html><body>orbix-spa</body></html>")},
		"assets/app.js": &fstest.MapFile{Data: []byte("console.log('orbix');")},
	}

	webSrv := api.NewWebServer(api.WebServerConfig{
		Admin:         adminSrv,
		Username:      "admin",
		PasswordHash:  hash,
		AllowedHosts:  allowedHosts,
		TrustProxy:    true,
		SessionTTL:    2 * time.Hour,
		StaticHandler: webui.HandlerFromFS(fakeFS),
		Logger:        logger,
		Now:           nowFn,
	})
	return webSrv, password, logMgr
}

// TestWebServerLogStreamSSE guards the SSE contract the browser panel relies on:
// entries arrive as named "log" events (the web client must listen for that
// event name, not only onmessage) and proxies are told not to buffer.
func TestWebServerLogStreamSSE(t *testing.T) {
	t.Parallel()

	webSrv, password, logMgr := setupTestWebServerWithLogs(t, []string{"panel.example.com"}, time.Now)
	handler := webSrv.Handler()

	loginPayload, _ := json.Marshal(map[string]string{"username": "admin", "password": password})
	req := httptest.NewRequest(http.MethodPost, "http://panel.example.com/api/web/auth/login", bytes.NewReader(loginPayload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", rec.Code, rec.Body.String())
	}
	sessionCookie := rec.Result().Cookies()[0]
	var sess struct {
		CSRFToken string `json:"csrf_token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sess); err != nil {
		t.Fatalf("decode login: %v", err)
	}

	createBody := `{"name":"sse-demo","repo_url":"https://github.com/example/demo","is_draft":true}`
	req = httptest.NewRequest(http.MethodPost, "http://panel.example.com/api/v1/apps", bytes.NewBufferString(createBody))
	req.AddCookie(sessionCookie)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Orbix-CSRF", sess.CSRFToken)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create app failed: %d %s", rec.Code, rec.Body.String())
	}
	var app struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &app); err != nil || app.ID == "" {
		t.Fatalf("decode app: %v (%s)", err, rec.Body.String())
	}

	logMgr.Append(app.ID, "stdout", "history-line", "")

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	req = httptest.NewRequest(http.MethodGet, "http://panel.example.com/api/v1/apps/sse-demo/logs?tail=10&follow=true", nil).WithContext(ctx)
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()

	go func() {
		time.Sleep(150 * time.Millisecond)
		logMgr.Append(app.ID, "stderr", "live-line", "")
	}()
	handler.ServeHTTP(rec, req) // returns when ctx expires

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for SSE stream, got %d: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("expected text/event-stream, got %q", ct)
	}
	if rec.Header().Get("X-Accel-Buffering") != "no" {
		t.Fatal("expected X-Accel-Buffering: no on SSE stream")
	}
	body := rec.Body.String()
	for _, want := range []string{"event: log\ndata: ", "history-line", "live-line"} {
		if !strings.Contains(body, want) {
			t.Fatalf("SSE body missing %q:\n%s", want, body)
		}
	}
}

func TestWebServerAuthCSRFRateLimitAndSPA(t *testing.T) {
	t.Parallel()

	currentTime := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	webSrv, password := setupTestWebServer(t, []string{"panel.example.com", "localhost"}, func() time.Time {
		return currentTime
	})
	handler := webSrv.Handler()

	// 1. Forbidden Host header rejected
	req := httptest.NewRequest(http.MethodGet, "http://evil.example.com/api/web/auth/session", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed host, got %d", rec.Code)
	}

	// 2. Unauthenticated session status + security headers + HSTS under proxy HTTPS
	req = httptest.NewRequest(http.MethodGet, "http://panel.example.com/api/web/auth/session", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for session status, got %d", rec.Code)
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("missing X-Frame-Options header")
	}
	if rec.Header().Get("Strict-Transport-Security") == "" {
		t.Fatalf("expected HSTS header when X-Forwarded-Proto=https")
	}
	var sessResp struct {
		Authenticated bool   `json:"authenticated"`
		Username      string `json:"username"`
		CSRFToken     string `json:"csrf_token"`
		WebMode       bool   `json:"web_mode"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sessResp); err != nil {
		t.Fatalf("decode session response: %v", err)
	}
	if sessResp.Authenticated || !sessResp.WebMode {
		t.Fatalf("expected unauthenticated web_mode=true, got %+v", sessResp)
	}

	// 3. Unauthenticated API call returns 401
	req = httptest.NewRequest(http.MethodGet, "http://panel.example.com/api/v1/apps", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /api/v1/apps, got %d", rec.Code)
	}

	// 4. Rate limiting on failed logins from same client IP via X-Forwarded-For
	for i := 0; i < 5; i++ {
		body := bytes.NewBufferString(`{"username":"admin","password":"wrong-password"}`)
		req = httptest.NewRequest(http.MethodPost, "http://panel.example.com/api/web/auth/login", body)
		req.RemoteAddr = "127.0.0.1:54321"
		req.Header.Set("X-Forwarded-For", "203.0.113.10")
		req.Header.Set("Content-Type", "application/json")
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, rec.Code)
		}
	}
	// 6th attempt from same IP must be rate limited (429)
	req = httptest.NewRequest(http.MethodPost, "http://panel.example.com/api/web/auth/login", bytes.NewBufferString(`{"username":"admin","password":"`+password+`"}`))
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set("X-Forwarded-For", "203.0.113.10")
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 rate limit after 5 failures, got %d", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header on 429")
	}

	// 5. Valid login from a fresh IP succeeds and sets HttpOnly/Secure/SameSite=Strict cookie
	loginPayload, _ := json.Marshal(map[string]string{"username": "admin", "password": password})
	req = httptest.NewRequest(http.MethodPost, "http://panel.example.com/api/web/auth/login", bytes.NewReader(loginPayload))
	req.RemoteAddr = "127.0.0.1:54322"
	req.Header.Set("X-Forwarded-For", "203.0.113.20")
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid login, got %d: %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "orbix_session" {
		t.Fatalf("expected orbix_session cookie, got %+v", cookies)
	}
	sessionCookie := cookies[0]
	if !sessionCookie.HttpOnly || !sessionCookie.Secure || sessionCookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("expected HttpOnly+Secure+SameSiteStrict cookie, got %+v", sessionCookie)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sessResp); err != nil {
		t.Fatalf("decode login response: %v", err)
	}
	if !sessResp.Authenticated || sessResp.CSRFToken == "" || sessResp.Username != "admin" {
		t.Fatalf("unexpected login response: %+v", sessResp)
	}

	// 6. Authenticated GET /api/v1/system/health succeeds
	req = httptest.NewRequest(http.MethodGet, "http://panel.example.com/api/v1/system/health", nil)
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/v1/system/health, got %d: %s", rec.Code, rec.Body.String())
	}

	// 7. Mutating POST /api/v1/apps WITHOUT CSRF fails (403)
	createBody := `{"name":"web-demo","repo_url":"https://github.com/example/demo","is_draft":true}`
	req = httptest.NewRequest(http.MethodPost, "http://panel.example.com/api/v1/apps", bytes.NewBufferString(createBody))
	req.AddCookie(sessionCookie)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when X-Orbix-CSRF is missing, got %d", rec.Code)
	}

	// 8. Mutating POST /api/v1/apps with cross-origin Origin fails (403)
	req = httptest.NewRequest(http.MethodPost, "http://panel.example.com/api/v1/apps", bytes.NewBufferString(createBody))
	req.AddCookie(sessionCookie)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Orbix-CSRF", sessResp.CSRFToken)
	req.Header.Set("Origin", "https://attacker.example")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin POST, got %d", rec.Code)
	}

	// 9. Mutating POST /api/v1/apps WITH valid CSRF succeeds (201)
	req = httptest.NewRequest(http.MethodPost, "http://panel.example.com/api/v1/apps", bytes.NewBufferString(createBody))
	req.AddCookie(sessionCookie)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Orbix-CSRF", sessResp.CSRFToken)
	req.Header.Set("Origin", "https://panel.example.com")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on valid authenticated POST, got %d: %s", rec.Code, rec.Body.String())
	}

	// 10. SPA static files & client-side route fallback
	req = httptest.NewRequest(http.MethodGet, "http://panel.example.com/assets/app.js", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("expected 200 immutable for /assets/app.js, got %d (%s)", rec.Code, rec.Header().Get("Cache-Control"))
	}

	req = httptest.NewRequest(http.MethodGet, "http://panel.example.com/apps/web-demo", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "orbix-spa") {
		t.Fatalf("expected SPA index fallback on client route, got %d: %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "http://panel.example.com/assets/missing.js", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing asset, got %d", rec.Code)
	}

	// 11. Logout invalidates session
	req = httptest.NewRequest(http.MethodPost, "http://panel.example.com/api/web/auth/logout", nil)
	req.AddCookie(sessionCookie)
	req.Header.Set("X-Orbix-CSRF", sessResp.CSRFToken)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on logout, got %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodGet, "http://panel.example.com/api/v1/apps", nil)
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout, got %d", rec.Code)
	}

	// 12. Session expiry via deterministic clock
	req = httptest.NewRequest(http.MethodPost, "http://panel.example.com/api/web/auth/login", bytes.NewReader(loginPayload))
	req.RemoteAddr = "127.0.0.1:54323"
	req.Header.Set("X-Forwarded-For", "203.0.113.21")
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("re-login failed: %d", rec.Code)
	}
	expCookie := rec.Result().Cookies()[0]
	currentTime = currentTime.Add(3 * time.Hour)

	req = httptest.NewRequest(http.MethodGet, "http://panel.example.com/api/v1/system/health", nil)
	req.AddCookie(expCookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after session expiry, got %d", rec.Code)
	}
}
