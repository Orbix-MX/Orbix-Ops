package secrets_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/secrets"
	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

func TestSecretManagerEncryptionAndSQLiteNoPlaintext(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	mgr1, err := secrets.NewManager(dir)
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}

	const secretVal = "sk-orbix-super-sensitive-api-key-99887766"
	ct1, nonce1, kv, err := mgr1.Encrypt(secretVal)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if kv != secrets.CurrentKeyVersion {
		t.Fatalf("unexpected key version: %d", kv)
	}
	if bytes.Contains(ct1, []byte(secretVal)) {
		t.Fatal("ciphertext must not contain plaintext")
	}

	// Second encryption must generate a different nonce.
	_, nonce2, _, err := mgr1.Encrypt(secretVal)
	if err != nil {
		t.Fatalf("second encrypt: %v", err)
	}
	if bytes.Equal(nonce1, nonce2) {
		t.Fatal("expected unique random nonces per encryption")
	}

	// Reload manager from disk (simulates daemon restart / OS reboot) and decrypt.
	mgr2, err := secrets.NewManager(dir)
	if err != nil {
		t.Fatalf("reload manager: %v", err)
	}
	decrypted, err := mgr2.Decrypt(ct1, nonce1)
	if err != nil {
		t.Fatalf("decrypt after reload: %v", err)
	}
	if decrypted != secretVal {
		t.Fatalf("expected %q, got %q", secretVal, decrypted)
	}

	// Persist in real SQLite DB and verify raw DB file contains zero plaintext occurrences.
	ctx := context.Background()
	dbPath := filepath.Join(dir, "orbix.db")
	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	store := sqlite.NewStore(db)
	now := time.Now().UTC()
	app := core.Application{ID: "app-sec", Name: "sec-app", RepoURL: "https://github.com/org/sec", CreatedAt: now, UpdatedAt: now}
	app.ApplyDefaults()
	if _, err := store.CreateApplication(ctx, app); err != nil {
		t.Fatalf("create app: %v", err)
	}
	if _, err := store.UpsertAppEnvVar(ctx, core.EnvVar{
		ID:         "env-1",
		AppID:      app.ID,
		Key:        "AI_API_KEY",
		Ciphertext: ct1,
		Nonce:      nonce1,
		IsSecret:   true,
		KeyVersion: kv,
		UpdatedAt:  now,
	}); err != nil {
		t.Fatalf("upsert secret env: %v", err)
	}
	// Checkpoint WAL and close before scanning file bytes.
	_, _ = db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE);")
	_ = db.Close()

	rawDB, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read sqlite file: %v", err)
	}
	if bytes.Contains(rawDB, []byte(secretVal)) {
		t.Fatal("SECURITY VIOLATION: plaintext secret found inside raw SQLite database file")
	}
}
