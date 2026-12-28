package api_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/orbix-deploy/orbix-deploy/internal/api"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

type mcpBlockingDeploys struct {
	*mcpBackend
	entered, release chan struct{}
	once             sync.Once
}

func (b *mcpBlockingDeploys) ListDeployments(ctx context.Context, ref string, n int64) ([]core.Deployment, error) {
	b.once.Do(func() { close(b.entered); <-b.release })
	return b.mcpBackend.ListDeployments(ctx, ref, n)
}

type mcpBlockingAudit struct {
	*mcpBackend
	entered, release chan struct{}
}

func (b *mcpBlockingAudit) InsertAuditEvent(ctx context.Context, ev core.AuditEvent) error {
	close(b.entered)
	<-b.release
	return b.mcpBackend.InsertAuditEvent(ctx, ev)
}

// A slow audit insert must not let a read out after its access was withdrawn.
func TestMCPDisableDuringAuditCutsTheRead(t *testing.T) {
	env := newMCPEnv(t, nil)
	audit := &mcpBlockingAudit{mcpBackend: env.mcpBackend, entered: make(chan struct{}), release: make(chan struct{})}
	srv, err := api.NewMCPServer(api.MCPServerDeps{Verifier: env.mcpBackend, Sessions: env.sessions, Apps: env.mcpBackend, Deployments: env.mcpBackend, Logs: env.logs, Audit: audit, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	defer srv.StopCalls()
	env.url = ts.URL + "/mcp"
	env.logs.Append("id-api", "stdout", "log that must be cut", "")
	cs := env.connect("tok-api1", mcpWithoutSessions)
	result := make(chan toolReply, 1)
	go func() { reply, _ := callTool(cs, "get_logs", args{"app": "api"}); result <- reply }()
	<-audit.entered
	env.setFlag("id-api", false)
	close(audit.release)
	got := <-result
	if len(got.Entries) > 0 {
		t.Fatalf("read returns logs after disable cancelled it during audit: %s", got.text)
	}
}

func TestMCPDisableWhileListingHidesTheApp(t *testing.T) {
	env := newMCPEnv(t, nil)
	dep := &mcpBlockingDeploys{mcpBackend: env.mcpBackend, entered: make(chan struct{}), release: make(chan struct{})}
	srv, err := api.NewMCPServer(api.MCPServerDeps{Verifier: env.mcpBackend, Sessions: env.sessions, Apps: env.mcpBackend, Deployments: dep, Logs: env.logs, Audit: env.mcpBackend, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	defer srv.StopCalls()
	env.url = ts.URL + "/mcp"
	cs := env.connect("tok-api1", mcpWithoutSessions)
	result := make(chan toolReply, 1)
	go func() { reply, _ := callTool(cs, "list_log_apps", args{}); result <- reply }()
	<-dep.entered
	env.setFlag("id-api", false)
	close(dep.release)
	got := <-result
	if len(got.Apps) > 0 {
		t.Fatalf("disabled app and deployment exposed after disable: %s", got.text)
	}
}

func TestMCPRejectsLongIDsAndBatches(t *testing.T) {
	env := newMCPEnv(t, nil)
	call := `{"jsonrpc":"2.0","id":%s,"method":"tools/call","params":{"name":"get_logs","arguments":{"app":"api"}}}`
	long := `"` + strings.Repeat("i", 16000) + `"`
	for name, body := range map[string]string{
		"long id":          fmt.Sprintf(call, long),
		"hidden by repeat": fmt.Sprintf(call, long+`,"ID":1`),
		"escaped key":      fmt.Sprintf(call, `1,"\u0069d":`+long),
		"batch":            "[" + fmt.Sprintf(call, "1") + "," + fmt.Sprintf(call, "2") + "]",
	} {
		t.Run(name, func(t *testing.T) {
			req, _ := http.NewRequest(http.MethodPost, env.url, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			req.Header.Set("Mcp-Protocol-Version", "2025-03-26")
			req.Header.Set("Authorization", "Bearer "+rawToken("tok-api1"))
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			raw, _ := io.ReadAll(res.Body)
			if res.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), "invalid_request") {
				t.Fatalf("status=%d body=%.200s", res.StatusCode, raw)
			}
		})
	}
}

func TestMCPRedactsURLPasswordWithApostrophe(t *testing.T) {
	env := newMCPEnv(t, nil)
	env.logs.Append("id-api", "stdout", "connect postgres://admin:abc'def@db:5432/app", "")
	cs := env.connect("tok-api1", mcpWithoutSessions)
	got := env.call(cs, "get_logs", args{"app": "api", "contains": "abc'def"})
	if len(got.Entries) > 0 {
		t.Fatalf("password leaks and contains matches it: %s", got.text)
	}
}

func TestMCPRedactsJSONPasswordWithApostrophe(t *testing.T) {
	env := newMCPEnv(t, nil)
	env.logs.Append("id-api", "stdout", `{"password":"abc'defghijkl"}`, "")
	cs := env.connect("tok-api1", mcpWithoutSessions)
	got := env.call(cs, "get_logs", args{"app": "api", "contains": "defghijkl"})
	if len(got.Entries) > 0 {
		t.Fatalf("JSON password suffix leaks and contains matches it: %s", got.text)
	}
}

type mcpStaleApps struct {
	*mcpBackend
	mu               sync.Mutex
	lists            int
	entered, release chan struct{}
}

func (a *mcpStaleApps) List(ctx context.Context) ([]core.Application, error) {
	snapshot, err := a.mcpBackend.List(ctx)
	a.mu.Lock()
	a.lists++
	n := a.lists
	a.mu.Unlock()
	if n == 2 {
		close(a.entered)
		<-a.release
	}
	return snapshot, err
}

// The last query may return data from before the flag was turned off.
func TestMCPDisableDuringFinalListHidesTheApp(t *testing.T) {
	env := newMCPEnv(t, nil)
	apps := &mcpStaleApps{mcpBackend: env.mcpBackend, entered: make(chan struct{}), release: make(chan struct{})}
	srv, err := api.NewMCPServer(api.MCPServerDeps{Verifier: env.mcpBackend, Sessions: env.sessions, Apps: apps, Deployments: env.mcpBackend, Logs: env.logs, Audit: env.mcpBackend, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	defer srv.StopCalls()
	env.url = ts.URL + "/mcp"
	cs := env.connect("tok-api1", mcpWithoutSessions)
	result := make(chan toolReply, 1)
	go func() { reply, _ := callTool(cs, "list_log_apps", args{}); result <- reply }()
	<-apps.entered
	env.setFlag("id-api", false)
	close(apps.release)
	got := <-result
	if len(got.Apps) > 0 {
		t.Fatalf("final snapshot still exposed a disabled app: %s", got.text)
	}
}
