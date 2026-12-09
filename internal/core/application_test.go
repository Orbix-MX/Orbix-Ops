package core_test

import (
	"errors"
	"testing"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

func TestApplicationValidation(t *testing.T) {
	t.Parallel()

	baseValid := func() core.Application {
		app := core.Application{
			Name:    "ai-agent-01",
			RepoURL: "https://github.com/example/ai-agent",
		}
		app.ApplyDefaults()
		return app
	}

	if err := baseValid().Validate(); err != nil {
		t.Fatalf("expected valid app, got error: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*core.Application)
	}{
		{
			name:   "empty name",
			mutate: func(a *core.Application) { a.Name = "" },
		},
		{
			name:   "invalid uppercase or spaces",
			mutate: func(a *core.Application) { a.Name = "bad name!" },
		},
		{
			name:   "leading hyphen",
			mutate: func(a *core.Application) { a.Name = "-agent" },
		},
		{
			name:   "embedded credentials in repo url",
			mutate: func(a *core.Application) { a.RepoURL = "https://ghp_secret@github.com/org/repo" },
		},
		{
			name:   "unsupported scheme in repo url",
			mutate: func(a *core.Application) { a.RepoURL = "file:///etc/passwd" },
		},
		{
			name:   "path traversal working dir",
			mutate: func(a *core.Application) { a.WorkingDir = "../../etc" },
		},
		{
			name:   "absolute unix working dir",
			mutate: func(a *core.Application) { a.WorkingDir = "/opt/app" },
		},
		{
			name:   "absolute windows drive working dir",
			mutate: func(a *core.Application) { a.WorkingDir = `C:\Windows\System32` },
		},
		{
			name:   "invalid branch starting with dash",
			mutate: func(a *core.Application) { a.Branch = "--upload-pack=evil" },
		},
		{
			name:   "invalid runtime",
			mutate: func(a *core.Application) { a.RuntimeType = "ruby" },
		},
		{
			name:   "invalid deploy strategy",
			mutate: func(a *core.Application) { a.DeployStrategy = "canary" },
		},
		{
			name:   "invalid health check path",
			mutate: func(a *core.Application) { a.HealthCheck.Path = "health" },
		},
		{
			name:   "out of range port",
			mutate: func(a *core.Application) { a.DesiredPort = 70000 },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := baseValid()
			tc.mutate(&app)
			err := app.Validate()
			if !errors.Is(err, core.ErrValidation) {
				t.Fatalf("expected ErrValidation for %s, got %v", tc.name, err)
			}
		})
	}
}
