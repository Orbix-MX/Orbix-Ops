package core_test

import (
	"errors"
	"testing"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

func TestHostnameValidation(t *testing.T) {
	t.Parallel()

	valid := []struct {
		in   string
		want string
	}{
		{"Agent.Example.COM", "agent.example.com"},
		{"api-1.prod.example.io.", "api-1.prod.example.io"},
		{"agent.orbix.local", "agent.orbix.local"},
	}
	for _, tc := range valid {
		got, err := core.NormalizeAndValidateHostname(tc.in)
		if err != nil {
			t.Fatalf("expected valid hostname %q, got err: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("expected %q, got %q", tc.want, got)
		}
	}

	invalid := []string{
		"",
		"localhost",
		"sub.localhost",
		"127.0.0.1",
		"*.example.com",
		"https://agent.example.com",
		"agent.example.com:8080",
		"agent.example.com/path",
		"singlelabel",
		"-bad.example.com",
	}
	for _, raw := range invalid {
		if _, err := core.NormalizeAndValidateHostname(raw); !errors.Is(err, core.ErrValidation) {
			t.Fatalf("expected ErrValidation for %q, got %v", raw, err)
		}
	}
}
