package core

import (
	"fmt"
	"time"
)

type TriggerType string

const (
	TriggerManual   TriggerType = "manual"
	TriggerWebhook  TriggerType = "webhook"
	TriggerRollback TriggerType = "rollback"
)

type DeploymentStatus string

const (
	DeploymentQueued         DeploymentStatus = "queued"
	DeploymentPreparing      DeploymentStatus = "preparing"
	DeploymentCloning        DeploymentStatus = "cloning"
	DeploymentInstalling     DeploymentStatus = "installing"
	DeploymentBuilding       DeploymentStatus = "building"
	DeploymentStarting       DeploymentStatus = "starting"
	DeploymentCheckingHealth DeploymentStatus = "checking_health"
	DeploymentPromoting      DeploymentStatus = "promoting"
	DeploymentSucceeded      DeploymentStatus = "succeeded"
	DeploymentFailed         DeploymentStatus = "failed"
	DeploymentCancelled      DeploymentStatus = "cancelled"
	DeploymentRollingBack    DeploymentStatus = "rolling_back"
	DeploymentRolledBack     DeploymentStatus = "rolled_back"
)

var allowedDeploymentTransitions = map[DeploymentStatus][]DeploymentStatus{
	DeploymentQueued: {
		DeploymentPreparing, DeploymentCancelled, DeploymentFailed,
	},
	DeploymentPreparing: {
		DeploymentCloning, DeploymentInstalling, DeploymentBuilding, DeploymentStarting, DeploymentFailed, DeploymentCancelled,
	},
	DeploymentCloning: {
		DeploymentInstalling, DeploymentBuilding, DeploymentStarting, DeploymentFailed, DeploymentCancelled,
	},
	DeploymentInstalling: {
		DeploymentBuilding, DeploymentStarting, DeploymentFailed, DeploymentCancelled,
	},
	DeploymentBuilding: {
		DeploymentStarting, DeploymentFailed, DeploymentCancelled,
	},
	DeploymentStarting: {
		DeploymentCheckingHealth, DeploymentFailed, DeploymentCancelled, DeploymentRollingBack,
	},
	DeploymentCheckingHealth: {
		DeploymentPromoting, DeploymentFailed, DeploymentCancelled, DeploymentRollingBack,
	},
	DeploymentPromoting: {
		DeploymentSucceeded, DeploymentRollingBack, DeploymentFailed,
	},
	DeploymentRollingBack: {
		DeploymentRolledBack, DeploymentFailed,
	},
}

// CanTransition reports whether moving from one deployment state to another is valid.
func CanTransition(from, to DeploymentStatus) bool {
	targets, ok := allowedDeploymentTransitions[from]
	if !ok {
		return false
	}
	for _, candidate := range targets {
		if candidate == to {
			return true
		}
	}
	return false
}

// IsTerminal reports whether the deployment has reached a final state.
func (s DeploymentStatus) IsTerminal() bool {
	switch s {
	case DeploymentSucceeded, DeploymentFailed, DeploymentCancelled, DeploymentRolledBack:
		return true
	default:
		return false
	}
}

type Deployment struct {
	ID            string
	AppID         string
	SequenceNum   int64
	CommitSHA     string
	CommitMessage string
	TriggerType   TriggerType
	Status        DeploymentStatus
	ReleaseDir    string
	AssignedPort  int
	ErrorMessage  string
	LogPath       string
	StartedAt     *time.Time
	FinishedAt    *time.Time
	CreatedAt     time.Time
}

// TransitionTo validates and applies a deployment state machine transition.
func (d *Deployment) TransitionTo(next DeploymentStatus, now time.Time) error {
	if !CanTransition(d.Status, next) {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, d.Status, next)
	}
	d.Status = next
	if next == DeploymentPreparing && d.StartedAt == nil {
		t := now.UTC()
		d.StartedAt = &t
	}
	if next.IsTerminal() {
		t := now.UTC()
		d.FinishedAt = &t
	}
	return nil
}
