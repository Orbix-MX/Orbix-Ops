package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/orbix-deploy/orbix-deploy/migrations"
)

func TestAgentMigrationExistingApplications(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "old.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 9); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO applications(id,name,repo_url,runtime_type,created_at,updated_at) VALUES ('old','old','','go','2026-12-27T00:00:00Z','2026-12-27T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatal(err)
	}
	var enabled int
	if err := db.QueryRow("SELECT agent_log_access FROM applications WHERE id='old'").Scan(&enabled); err != nil || enabled != 0 {
		t.Fatal("existing app enabled", err)
	}
	if _, err := db.Exec("UPDATE applications SET agent_log_access=2"); err == nil {
		t.Fatal("missing boolean constraint")
	}
	if _, err := provider.Down(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Down(ctx); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM applications WHERE id='old'").Scan(&count); err != nil || count != 1 {
		t.Fatal("rollback lost application", err)
	}
}
