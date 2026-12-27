package service_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
)

type manualClock struct {
	mu  sync.Mutex
	now time.Time
}

func newManualClock() *manualClock {
	return &manualClock{now: time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)}
}

func (c *manualClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *manualClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func activity(token, client string) service.AgentCall {
	return service.AgentCall{TokenID: token, TokenName: token + "-name", ClientName: client, ClientVersion: "1.0", RemoteAddr: "127.0.0.1"}
}

func waitTrue(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestAgentRegistryGroupsByTokenAndClient(t *testing.T) {
	t.Parallel()
	reg := service.NewAgentSessionRegistry(newManualClock().Now)
	call := activity("tok-a", "claude")
	call.Tool = "get_logs"
	id := reg.Touch(call)
	if again := reg.Touch(call); again != id {
		t.Fatalf("same token and client got two sessions: %s, %s", id, again)
	}
	if reg.Touch(activity("tok-a", "codex")) == id || reg.Touch(activity("tok-b", "claude")) == id {
		t.Fatal("another client or token must get its own session")
	}
	anonymous := reg.Touch(activity("tok-a", ""))
	reg.RecordAppRead(id, "api")

	sessions := reg.ListAgentSessions()
	if len(sessions) != 4 {
		t.Fatalf("got %d sessions, want 4", len(sessions))
	}
	for _, s := range sessions {
		switch s.ID {
		case id:
			if s.CallsByTool["get_logs"] != 2 || len(s.AppsRead) != 1 || s.AppsRead[0] != "api" || !s.Connected || s.MCPSessionID != "" {
				t.Errorf("unexpected record: %+v", s)
			}
		case anonymous:
			if s.ClientName != "" {
				t.Errorf("anonymous client has name %q", s.ClientName)
			}
		}
	}
}

func TestAgentRegistryConnectedAndExpiry(t *testing.T) {
	t.Parallel()
	clock := newManualClock()
	reg := service.NewAgentSessionRegistry(clock.Now)
	var closed atomic.Int32
	reg.AttachMCPSession(activity("tok-a", "idle"), service.AgentMCPSession{ID: "mcp-1", Close: func() { closed.Add(1) }})
	following := reg.Touch(activity("tok-a", "following"))
	_, done := reg.BeginRead(context.Background(), following, "app-1", true)

	find := func(client string) *core.AgentSession {
		for _, s := range reg.ListAgentSessions() {
			if s.ClientName == client {
				return &s
			}
		}
		return nil
	}
	clock.Advance(5*time.Minute - time.Second)
	if !find("idle").Connected {
		t.Fatal("must be connected before 5 minutes")
	}
	clock.Advance(time.Second)
	if find("idle").Connected {
		t.Fatal("must not be connected after 5 minutes without activity")
	}
	if s := find("following"); !s.Connected || s.OpenFollows != 1 {
		t.Fatalf("an open follow keeps the agent connected: %+v", s)
	}
	clock.Advance(25 * time.Minute)
	if find("idle") != nil {
		t.Fatal("must expire after 30 minutes")
	}
	waitTrue(t, "the MCP session to close", func() bool { return closed.Load() == 1 })
	if find("following") == nil {
		t.Fatal("a session with an open follow must not expire")
	}
	done()
	if s := find("following"); s == nil || s.OpenFollows != 0 {
		t.Fatalf("after the follow: %+v", s)
	}
	clock.Advance(30 * time.Minute)
	if find("following") != nil {
		t.Fatal("must expire once the follow ended")
	}
}

func TestAgentRegistryCancelsByAppTokenAndSession(t *testing.T) {
	t.Parallel()
	reg := service.NewAgentSessionRegistry(nil)
	a := reg.Touch(activity("tok-a", "one"))
	b := reg.Touch(activity("tok-b", "two"))
	begin := func(session, app string) context.Context {
		ctx, done := reg.BeginRead(context.Background(), session, app, true)
		t.Cleanup(done)
		return ctx
	}
	aApp1, aApp2, bApp1, bApp2 := begin(a, "app-1"), begin(a, "app-2"), begin(b, "app-1"), begin(b, "app-2")

	reg.AgentLogAccessDisabled("app-1")
	for _, ctx := range []context.Context{aApp1, bApp1} {
		if !errors.Is(context.Cause(ctx), service.ErrAgentLogAccessDisabled) {
			t.Fatalf("cause = %v", context.Cause(ctx))
		}
	}
	if aApp2.Err() != nil || bApp2.Err() != nil {
		t.Fatal("reads of other apps must go on")
	}

	reg.AgentTokenRevoked("tok-a")
	if !errors.Is(context.Cause(aApp2), service.ErrAgentTokenRevoked) || bApp2.Err() != nil {
		t.Fatalf("revoke: a=%v b=%v", context.Cause(aApp2), bApp2.Err())
	}

	got, err := reg.DisconnectAgentSession(b)
	if err != nil || got.TokenID != "tok-b" || got.OpenFollows != 2 {
		t.Fatalf("disconnect = %+v, %v", got, err)
	}
	if !errors.Is(context.Cause(bApp2), service.ErrAgentDisconnected) {
		t.Fatalf("disconnect cause = %v", context.Cause(bApp2))
	}
	if _, err := reg.DisconnectAgentSession(b); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("second disconnect = %v, want ErrNotFound", err)
	}
	if late, _ := reg.BeginRead(context.Background(), b, "app-2", true); late.Err() == nil {
		t.Fatal("a read of a closed session must start cancelled")
	}
	if n := len(reg.ListAgentSessions()); n != 0 {
		t.Fatalf("%d sessions left", n)
	}
}

func TestAgentRegistryMCPSessionLifecycle(t *testing.T) {
	t.Parallel()
	reg := service.NewAgentSessionRegistry(nil)
	var mu sync.Mutex
	closed := map[string]bool{}
	attach := func(id string) {
		reg.AttachMCPSession(activity("tok-a", "claude"), service.AgentMCPSession{ID: id, Close: func() {
			mu.Lock()
			defer mu.Unlock()
			closed[id] = true
		}})
	}
	for i := range 8 {
		attach(fmt.Sprintf("mcp-%d", i))
	}
	reg.UseMCPSession("mcp-0")
	attach("mcp-8") // over the limit: closes the least recently used, which is mcp-1
	waitTrue(t, "mcp-1 to close", func() bool { mu.Lock(); defer mu.Unlock(); return closed["mcp-1"] })
	mu.Lock()
	if len(closed) != 1 {
		t.Errorf("closed %v, want only mcp-1", closed)
	}
	mu.Unlock()
	if s := reg.ListAgentSessions(); len(s) != 1 || s[0].MCPSessionID != "mcp-8" {
		t.Fatalf("sessions = %+v", s)
	}
	for _, i := range []int{0, 2, 3, 4, 5, 6, 7} {
		reg.DetachMCPSession(fmt.Sprintf("mcp-%d", i))
	}
	if len(reg.ListAgentSessions()) != 1 {
		t.Fatal("record must stay while it has MCP sessions")
	}
	reg.DetachMCPSession("mcp-8")
	if len(reg.ListAgentSessions()) != 0 {
		t.Fatal("record must go away with its last MCP session")
	}
}

func TestAgentRegistryBoundsClientControlledData(t *testing.T) {
	t.Parallel()
	clock := newManualClock()
	reg := service.NewAgentSessionRegistry(clock.Now)
	other := reg.Touch(activity("tok-b", "victim"))
	busy := reg.Touch(activity("tok-a", "busy"))
	busyCtx, done := reg.BeginRead(context.Background(), busy, "app-1", true)
	defer done()
	for i := range 500 {
		clock.Advance(time.Millisecond)
		reg.Touch(activity("tok-a", fmt.Sprintf("client-%d-%s", i, strings.Repeat("é", 5000))))
	}
	var fromA int
	var otherAlive bool
	for _, s := range reg.ListAgentSessions() {
		if len(s.ClientName) > 100 {
			t.Errorf("client name was not cut: %d bytes", len(s.ClientName))
		}
		if s.TokenID == "tok-a" {
			fromA++
		}
		otherAlive = otherAlive || s.ID == other
	}
	if fromA != 20 || !otherAlive {
		t.Fatalf("token A has %d sessions (want 20), token B alive=%v", fromA, otherAlive)
	}
	if busyCtx.Err() != nil {
		t.Fatal("a session with an open read must be the last one dropped")
	}
}

func TestAgentRegistryStop(t *testing.T) {
	t.Parallel()
	reg := service.NewAgentSessionRegistry(nil)
	id := reg.Touch(activity("tok-a", "claude"))
	ctx, done := reg.BeginRead(context.Background(), id, "app-1", true)
	defer done()
	reg.Stop()
	if !errors.Is(context.Cause(ctx), service.ErrAgentListenerStopped) {
		t.Fatalf("cause = %v", context.Cause(ctx))
	}
	closed := make(chan struct{})
	reg.AttachMCPSession(activity("tok-a", "claude"), service.AgentMCPSession{ID: "late", Close: func() { close(closed) }})
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("a session attached after Stop must be closed")
	}
}

// The CLI prints the client name and version, so nothing in them may drive a terminal.
func TestAgentRegistryCleansClientInfo(t *testing.T) {
	t.Parallel()
	reg := service.NewAgentSessionRegistry(nil)
	call := activity("tok-a", "\x1b]0;owned\x07\x1b[31mevil\u202e\u200b-bot\x1b[0m\r\n\tfake  row\x00\u009b2J")
	call.ClientVersion = "1.\x1b[2J0\U000E0041\n9.9"
	id := reg.Touch(call)
	s := reg.ListAgentSessions()
	if s[0].ClientName != "evil-bot fake row" || s[0].ClientVersion != "1.0 9.9" {
		t.Fatalf("stored client = %+q %+q", s[0].ClientName, s[0].ClientVersion)
	}
	if again := reg.Touch(activity("tok-a", "\u200b\x1b[0m")); again == id {
		t.Fatal("another client must not share the session")
	}
	for _, s := range reg.ListAgentSessions() {
		if s.ID != id && s.ClientName != "" {
			t.Fatalf("a name with only hidden characters must be empty, got %+q", s.ClientName)
		}
	}
	long := reg.Touch(activity("tok-b", strings.Repeat("\x1b[1m", 10)+strings.Repeat("é", 100_000)))
	for _, s := range reg.ListAgentSessions() {
		if s.ID == long && s.ClientName != strings.Repeat("é", 50) {
			t.Fatalf("long name was cut to %d bytes: %+q", len(s.ClientName), s.ClientName)
		}
	}
}
