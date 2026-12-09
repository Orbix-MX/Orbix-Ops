package godaddy_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/dns/godaddy"
	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

func TestGoDaddyClientDomainSplitAndARecordConflictProtection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	records := map[string][]godaddy.DNSRecord{
		"taken": {{Type: "A", Name: "taken", Data: "198.51.100.10", TTL: 600}},
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "sso-key gd-key:gd-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"UNABLE_TO_AUTHENTICATE","message":"invalid key"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/domains":
			_, _ = w.Write([]byte(`[{"domain":"example.com"}]`))
		case r.Method == http.MethodGet && r.URL.Path == "/domains/example.com":
			_, _ = w.Write([]byte(`{"domain":"example.com","status":"ACTIVE"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/domains/example.com/records/A/taken":
			_ = json.NewEncoder(w).Encode(records["taken"])
		case r.Method == http.MethodGet && r.URL.Path == "/domains/example.com/records/A/argos":
			list := records["argos"]
			if list == nil {
				list = []godaddy.DNSRecord{}
			}
			_ = json.NewEncoder(w).Encode(list)
		case r.Method == http.MethodPut && r.URL.Path == "/domains/example.com/records/A/argos":
			var body []godaddy.DNSRecord
			_ = json.NewDecoder(r.Body).Decode(&body)
			records["argos"] = body
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodDelete && r.URL.Path == "/domains/example.com/records/A/argos":
			delete(records, "argos")
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":"NOT_FOUND","message":"not found"}`))
		}
	}))
	defer ts.Close()

	gd := godaddy.NewClientWithBaseURL(ts.URL, "gd-key", "gd-secret")
	if err := gd.VerifyCredentials(ctx); err != nil {
		t.Fatalf("verify credentials: %v", err)
	}

	root, rel, err := gd.ResolveDomainSplit(ctx, "argos.example.com")
	if err != nil || root != "example.com" || rel != "argos" {
		t.Fatalf("unexpected domain split: root=%q rel=%q err=%v", root, rel, err)
	}

	// Unmanaged conflicting A record must return ErrConflict.
	if err := gd.EnsureARecord(ctx, "example.com", "taken", "203.0.113.50"); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("expected ErrConflict for conflicting GoDaddy A record, got %v", err)
	}

	// Free record must be created and deleted cleanly.
	if err := gd.EnsureARecord(ctx, "example.com", "argos", "203.0.113.50"); err != nil {
		t.Fatalf("ensure A record: %v", err)
	}
	if len(records["argos"]) != 1 || records["argos"][0].Data != "203.0.113.50" {
		t.Fatalf("unexpected stored A record: %+v", records["argos"])
	}
	if err := gd.DeleteARecord(ctx, "example.com", "argos"); err != nil {
		t.Fatalf("delete A record: %v", err)
	}
	if len(records["argos"]) != 0 {
		t.Fatal("expected A record deleted")
	}
}
