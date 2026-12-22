package sqlite

import (
	"context"
	"database/sql"
	"testing"

	"github.com/orbix-deploy/orbix-deploy/migrations"
	"github.com/pressly/goose/v3"
)

func TestNodeMigration(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := applyPragmas(ctx, db); err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.UpTo(ctx, 7); err != nil {
		t.Fatal(err)
	}
	execute := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	execute(`INSERT INTO applications(id,name,repo_url,runtime_type,created_at,updated_at,source_type,local_path,is_draft)
 VALUES ('a','demo','','go','t','t','local','/app',1)`)
	execute(`INSERT INTO deployments(id,app_id,sequence_num,trigger_type,status,created_at)
 VALUES ('d','a',1,'manual','succeeded','t')`)
	check := func(want string) {
		t.Helper()
		var got string
		err := db.QueryRow(`SELECT a.runtime_type FROM applications a JOIN deployments d ON a.id=d.app_id
 WHERE d.id='d' AND a.local_path='/app' AND a.is_draft=1 AND NOT EXISTS(SELECT 1 FROM pragma_foreign_key_check)`).Scan(&got)
		if err != nil || got != want {
			t.Fatalf("expected %s, got %q, %v", want, got, err)
		}
	}
	if _, err = p.UpTo(ctx, 8); err != nil {
		t.Fatal(err)
	}
	check("go")
	execute("UPDATE applications SET runtime_type='node'")
	if _, err = p.Down(ctx); err == nil {
		t.Fatal("unsafe rollback")
	}
	check("node")
	execute("UPDATE applications SET runtime_type='go'")
	if _, err = p.Down(ctx); err != nil {
		t.Fatal(err)
	}
	check("go")
	if _, err = db.Exec("UPDATE applications SET runtime_type='node'"); err == nil {
		t.Fatal("old constraint missing")
	}
}
