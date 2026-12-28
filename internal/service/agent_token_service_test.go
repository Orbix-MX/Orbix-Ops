package service_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/storage/sqlite"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
	"github.com/orbix-deploy/orbix-deploy/internal/service"
)

type accessNotice struct{ apps, tokens []string }

func (n *accessNotice) AgentLogAccessDisabled(id string) { n.apps = append(n.apps, id) }
func (n *accessNotice) AgentTokenRevoked(id string)      { n.tokens = append(n.tokens, id) }

type countingTokens struct {
	service.AgentTokenRepository
	reads, touches int
}

func (r *countingTokens) GetAgentToken(ctx context.Context, id string) (core.AgentToken, []byte, error) {
	r.reads++
	return r.AgentTokenRepository.GetAgentToken(ctx, id)
}
func (r *countingTokens) TouchAgentToken(ctx context.Context, id string, at time.Time) error {
	r.touches++
	return r.AgentTokenRepository.TouchAgentToken(ctx, id, at)
}
func TestAgentTokenLifecycle(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "agent.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := sqlite.NewStore(db)
	apps := service.NewApplicationService(store, store, nil)
	notice := &accessNotice{}
	apps.SetAgentAccessNotifier(notice)
	app, err := apps.Create(ctx, "test", core.Application{Name: "demo", IsDraft: true, AgentLogAccess: true})
	if err != nil {
		t.Fatal(err)
	}
	if app.AgentLogAccess {
		t.Fatal("new app enabled")
	}
	app, err = apps.SetAgentLogAccess(ctx, "test", app.Name, true)
	if err != nil || !app.AgentLogAccess {
		t.Fatal("enable", err)
	}
	stale := app
	if _, err = apps.SetAgentLogAccess(ctx, "test", app.ID, false); err != nil {
		t.Fatal(err)
	}
	if updated, err := store.UpdateApplication(ctx, stale); err != nil || updated.AgentLogAccess {
		t.Fatal("stale update restored flag", err)
	}
	if len(notice.apps) != 1 {
		t.Fatal("missing disable notification")
	}
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	repo := &countingTokens{AgentTokenRepository: store}
	svc := service.NewAgentTokenService(service.AgentTokenServiceConfig{Repo: repo, Apps: apps, Audit: store, Notifier: notice, Now: func() time.Time { return now }})
	token, raw, err := svc.Create(ctx, "test", "reader", []string{app.Name}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if token.AppIDs[0] != app.ID || token.ExpiresAt.Sub(now) != core.AgentTokenDefaultTTL {
		t.Fatal("invalid token metadata")
	}
	if _, _, err := svc.Create(ctx, "test", "reader", []string{"*"}, 1); !errors.Is(err, core.ErrAlreadyExists) {
		t.Fatal("duplicate name", err)
	}
	for _, bad := range []struct {
		apps []string
		days int
	}{{nil, 90}, {[]string{"missing"}, 90}, {[]string{"*", app.ID}, 90}, {[]string{"*"}, 366}, {[]string{"*"}, -1}} {
		if _, _, err := svc.Create(ctx, "test", "bad", bad.apps, bad.days); !errors.Is(err, core.ErrValidation) {
			t.Fatal("accepted invalid request", err)
		}
	}
	if _, _, err := svc.Create(ctx, "test", " ", []string{"*"}, 1); !errors.Is(err, core.ErrValidation) {
		t.Fatal("accepted blank name")
	}
	verified, err := svc.VerifyAgentToken(ctx, raw)
	if err != nil || verified.ID != token.ID {
		t.Fatal("verify", err)
	}
	if _, err := svc.VerifyAgentToken(ctx, raw); err != nil {
		t.Fatal(err)
	}
	if repo.touches != 1 {
		t.Fatal("last used updated too often")
	}
	now = now.Add(time.Minute)
	if _, err := svc.VerifyAgentToken(ctx, raw); err != nil {
		t.Fatal(err)
	}
	if repo.touches != 2 {
		t.Fatal("last used not refreshed")
	}
	rows, err := db.Query("SELECT token_hash,scopes,app_ids FROM agent_tokens")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var hash []byte
		var scopes, ids string
		if err := rows.Scan(&hash, &scopes, &ids); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(hash)+scopes+ids, raw) || strings.Contains(string(hash), raw[18:]) {
			t.Fatal("plaintext persisted")
		}
	}
	rows.Close()
	events, err := store.ListRecentAuditEvents(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if strings.Contains(ev.MetadataJSON, raw) || strings.Contains(ev.MetadataJSON, raw[18:]) {
			t.Fatal("secret audited")
		}
	}
	before := repo.reads
	for _, bad := range []string{"", raw[:60], raw + "x", "bad" + raw[3:], raw[:17] + "-" + raw[18:], raw[:9] + "A" + raw[10:], raw[:18] + "!" + raw[19:]} {
		if _, err := svc.VerifyAgentToken(ctx, bad); err == nil {
			t.Fatal("accepted malformed token")
		}
	}
	if repo.reads != before {
		t.Fatal("malformed token reached database")
	}
	// Base64url secrets may contain underscores, including in the middle.
	secret := base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("\xff", 32)))
	hash := sha256.Sum256([]byte(secret))
	special := token
	special.ID = "under123"
	special.Name = "underscore"
	if err := store.CreateAgentToken(ctx, special, hash[:]); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.VerifyAgentToken(ctx, "orbx_agt_"+special.ID+"_"+secret); err != nil {
		t.Fatal("underscore secret failed", err)
	}
	now = token.ExpiresAt
	if _, err := svc.VerifyAgentToken(ctx, raw); err == nil {
		t.Fatal("expired token accepted")
	}
	now = now.Add(-time.Hour)
	if err := svc.Revoke(ctx, "test", token.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Revoke(ctx, "test", token.ID); err != nil {
		t.Fatal("repeat revoke", err)
	}
	if len(notice.tokens) != 2 {
		t.Fatal("missing revoke notification")
	}
	if _, err := svc.VerifyAgentToken(ctx, raw); err == nil {
		t.Fatal("revoked token accepted")
	}
	if err := svc.Revoke(ctx, "test", "missing"); !errors.Is(err, core.ErrNotFound) {
		t.Fatal("unknown revoke", err)
	}
	if _, _, err := svc.Create(ctx, "test", "reader", []string{"*"}, 1); err != nil {
		t.Fatal("revoked name cannot be reused", err)
	}
	if err := apps.Delete(ctx, "test", app.ID); err != nil {
		t.Fatal(err)
	}
	if len(notice.apps) != 2 {
		t.Fatal("delete notification missing")
	}
	db.Close()
	if _, err := svc.VerifyAgentToken(ctx, "orbx_agt_"+special.ID+"_"+secret); err == nil {
		t.Fatal("storage failure allowed access")
	}
}
