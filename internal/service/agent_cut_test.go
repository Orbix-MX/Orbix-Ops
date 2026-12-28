package service_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
)

type agentAuditGate struct {
	service.AuditRecorder
	entered, release chan struct{}
}

func (a *agentAuditGate) InsertAuditEvent(ctx context.Context, ev core.AuditEvent) error {
	if ev.Action == core.AuditActionAgentLogAccessDisable {
		close(a.entered)
		<-a.release
	}
	return a.AuditRecorder.InsertAuditEvent(ctx, ev)
}

func TestDisableCutsReadsBeforeTheAudit(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "orbix.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := sqlite.NewStore(db)
	gate := &agentAuditGate{AuditRecorder: store, entered: make(chan struct{}), release: make(chan struct{})}
	apps := service.NewApplicationService(store, gate, nil)
	registry := service.NewAgentSessionRegistry(nil)
	apps.SetAgentAccessNotifier(registry)
	app, err := apps.Create(ctx, "test", core.Application{Name: "demo", IsDraft: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = apps.SetAgentLogAccess(ctx, "test", app.ID, true); err != nil {
		t.Fatal(err)
	}
	id := registry.Touch(service.AgentCall{TokenID: "tok"})
	readCtx, done := registry.BeginRead(ctx, id, app.ID, true)
	defer done()
	finished := make(chan error, 1)
	go func() { _, err := apps.SetAgentLogAccess(ctx, "test", app.ID, false); finished <- err }()
	<-gate.entered
	current, err := apps.Get(ctx, app.ID)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-readCtx.Done():
	case <-time.After(1100 * time.Millisecond):
		t.Errorf("persisted flag=%v but follow is still not cancelled after 1.1 seconds", current.AgentLogAccess)
	}
	close(gate.release)
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
}

func TestRevokeCutsReadsBeforeTheAudit(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "orbix.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := sqlite.NewStore(db)
	registry := service.NewAgentSessionRegistry(nil)
	var readCtx context.Context
	auditedAfterCut := false
	audit := agentAuditFunc(func(ev core.AuditEvent) {
		if ev.Action == core.AuditActionAgentTokenRevoke {
			auditedAfterCut = readCtx.Err() != nil
		}
	})
	tokens := service.NewAgentTokenService(service.AgentTokenServiceConfig{Repo: store, Apps: service.NewApplicationService(store, store, nil), Audit: audit, Notifier: registry})
	token, _, err := tokens.Create(ctx, "test", "bot", []string{"*"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	var done func()
	readCtx, done = registry.BeginRead(ctx, registry.Touch(service.AgentCall{TokenID: token.ID}), "app", true)
	defer done()
	if err := tokens.Revoke(ctx, "test", token.ID); err != nil {
		t.Fatal(err)
	}
	if !auditedAfterCut {
		t.Fatal("the revoke was audited before open reads were cut")
	}
}

type agentAuditFunc func(core.AuditEvent)

func (f agentAuditFunc) InsertAuditEvent(_ context.Context, ev core.AuditEvent) error {
	f(ev)
	return nil
}
