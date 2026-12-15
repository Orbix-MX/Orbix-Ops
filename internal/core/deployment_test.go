package core_test

import (
	"errors"
	"testing"
	"time"

	"github.com/orbix-deploy/orbix-deploy/internal/core"
)

func TestDeploymentStateMachine(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	d := core.Deployment{
		ID:     "dep-1",
		AppID:  "app-1",
		Status: core.DeploymentQueued,
	}

	happyPath := []core.DeploymentStatus{
		core.DeploymentPreparing,
		core.DeploymentCloning,
		core.DeploymentInstalling,
		core.DeploymentBuilding,
		core.DeploymentStarting,
		core.DeploymentCheckingHealth,
		core.DeploymentPromoting,
		core.DeploymentSucceeded,
	}

	for _, next := range happyPath {
		if err := d.TransitionTo(next, now); err != nil {
			t.Fatalf("unexpected error transitioning to %s: %v", next, err)
		}
	}

	if d.StartedAt == nil {
		t.Fatal("expected StartedAt to be set on preparing transition")
	}
	if d.FinishedAt == nil {
		t.Fatal("expected FinishedAt to be set on terminal succeeded transition")
	}
	if !d.Status.IsTerminal() {
		t.Fatal("expected succeeded to be terminal")
	}

	// Terminal state must reject further transitions.
	if err := d.TransitionTo(core.DeploymentFailed, now); !errors.Is(err, core.ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition from terminal state, got %v", err)
	}

	// Skipping directly from queued to succeeded must fail.
	bad := core.Deployment{Status: core.DeploymentQueued}
	if err := bad.TransitionTo(core.DeploymentSucceeded, now); !errors.Is(err, core.ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition for queued->succeeded, got %v", err)
	}

	// Local folder deployment path: preparing -> installing directly without cloning.
	localDep := core.Deployment{Status: core.DeploymentQueued}
	for _, next := range []core.DeploymentStatus{
		core.DeploymentPreparing,
		core.DeploymentInstalling,
		core.DeploymentBuilding,
		core.DeploymentStarting,
		core.DeploymentCheckingHealth,
		core.DeploymentPromoting,
		core.DeploymentSucceeded,
	} {
		if err := localDep.TransitionTo(next, now); err != nil {
			t.Fatalf("unexpected error on local path transition to %s: %v", next, err)
		}
	}
}
