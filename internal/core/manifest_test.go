package core_test

import (
	"errors"
	"testing"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

func TestManifestParsePrecedenceAndSecretRejection(t *testing.T) {
	t.Parallel()

	validYAML := []byte(`
version: 1
application:
  name: ai-agent
runtime:
  type: python
  version: "3.12"
build:
  install_command: "uv sync --frozen"
run:
  command: "uvicorn main:app --host 127.0.0.1 --port ${PORT}"
healthcheck:
  path: /healthz
  interval: 5s
  timeout: 3s
  retries: 4
env:
  LOG_LEVEL: info
required_secrets:
  - AI_API_KEY
`)

	m, err := core.ParseManifest(validYAML)
	if err != nil {
		t.Fatalf("parse valid manifest: %v", err)
	}

	// Admin override on StartCmd MUST take precedence over orbix.yaml.
	app := core.Application{
		Name:     "ai-agent",
		RepoURL:  "https://github.com/org/repo",
		StartCmd: "python custom_entry.py",
	}
	app.ApplyDefaults()
	merged := m.MergeIntoApplication(app)
	if merged.StartCmd != "python custom_entry.py" {
		t.Fatalf("expected admin StartCmd override preserved, got %q", merged.StartCmd)
	}
	if merged.InstallCmd != "uv sync --frozen" || merged.RuntimeType != core.RuntimePython || merged.HealthCheck.Path != "/healthz" {
		t.Fatalf("expected manifest defaults applied to unset fields: %+v", merged)
	}

	// Missing required secret must fail validation.
	if err := m.ValidateRequiredSecrets(map[string]string{}); !errors.Is(err, core.ErrValidation) {
		t.Fatalf("expected ErrValidation for missing required secret, got %v", err)
	}
	if err := m.ValidateRequiredSecrets(map[string]string{"AI_API_KEY": "sk-123"}); err != nil {
		t.Fatalf("unexpected error when required secret present: %v", err)
	}

	// Plaintext secrets block MUST be rejected.
	forbiddenYAML := []byte(`
version: 1
secrets:
  AI_API_KEY: "sk-plaintext-leak"
`)
	if _, err := core.ParseManifest(forbiddenYAML); !errors.Is(err, core.ErrValidation) {
		t.Fatalf("expected ErrValidation for plaintext secrets in orbix.yaml, got %v", err)
	}
}
