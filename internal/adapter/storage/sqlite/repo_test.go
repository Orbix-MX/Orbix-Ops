package sqlite_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

func TestSQLiteStoreLifecycle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	dbPath := filepath.Join(t.TempDir(), "orbix.db")
	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	// Verify WAL mode and foreign_keys are active.
	var journalMode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode;").Scan(&journalMode); err != nil {
		t.Fatalf("query journal_mode: %v", err)
	}
	if journalMode != "wal" {
		t.Fatalf("expected wal journal_mode, got %q", journalMode)
	}
	var fk int
	if err := db.QueryRowContext(ctx, "PRAGMA foreign_keys;").Scan(&fk); err != nil {
		t.Fatalf("query foreign_keys: %v", err)
	}
	if fk != 1 {
		t.Fatalf("expected foreign_keys=1, got %d", fk)
	}

	store := sqlite.NewStore(db)
	now := time.Now().UTC().Truncate(time.Millisecond)

	app := core.Application{
		ID:          "app-1",
		Name:        "python-agent",
		Description: "Reference AI agent",
		RepoURL:     "https://github.com/orbix-deploy/python-agent",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	app.ApplyDefaults()

	created, err := store.CreateApplication(ctx, app)
	if err != nil {
		t.Fatalf("create app: %v", err)
	}
	if created.Name != "python-agent" || created.DeployStrategy != core.StrategyBlueGreen {
		t.Fatalf("unexpected created app: %+v", created)
	}

	// Duplicate name must fail with ErrAlreadyExists.
	dup := app
	dup.ID = "app-2"
	if _, err := store.CreateApplication(ctx, dup); !errors.Is(err, core.ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists on duplicate name, got %v", err)
	}

	got, err := store.GetApplicationByName(ctx, "python-agent")
	if err != nil {
		t.Fatalf("get by name: %v", err)
	}
	if got.ID != created.ID {
		t.Fatalf("expected ID %s, got %s", created.ID, got.ID)
	}

	// Audit event persistence.
	err = store.InsertAuditEvent(ctx, core.AuditEvent{
		ID:           "aud-1",
		Actor:        "cli",
		Action:       "application.create",
		ResourceType: "application",
		ResourceID:   created.ID,
		Outcome:      core.AuditSuccess,
		MetadataJSON: `{"name":"python-agent"}`,
		CreatedAt:    now,
	})
	if err != nil {
		t.Fatalf("insert audit event: %v", err)
	}

	events, err := store.ListRecentAuditEvents(ctx, 10)
	if err != nil || len(events) != 1 || events[0].Action != "application.create" {
		t.Fatalf("unexpected audit events: %+v, err=%v", events, err)
	}

	// Verify online WAL-safe backup (VACUUM INTO) creates a valid standalone copy.
	backupPath := filepath.Join(t.TempDir(), "backup.db")
	size, err := store.BackupTo(ctx, backupPath)
	if err != nil || size == 0 {
		t.Fatalf("backup failed: size=%d err=%v", size, err)
	}
	backupDB, err := sqlite.Open(ctx, backupPath)
	if err != nil {
		t.Fatalf("open backup sqlite: %v", err)
	}
	defer backupDB.Close()
	backupStore := sqlite.NewStore(backupDB)
	if _, err := backupStore.GetApplicationByName(ctx, "python-agent"); err != nil {
		t.Fatalf("expected python-agent in backup db: %v", err)
	}

	// Delete & verify not found.
	if err := store.DeleteApplication(ctx, created.ID); err != nil {
		t.Fatalf("delete app: %v", err)
	}
	if _, err := store.GetApplicationByID(ctx, created.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}
