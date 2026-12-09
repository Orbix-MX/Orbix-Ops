package core

import "time"

type WebhookEventStatus string

const (
	WebhookAccepted  WebhookEventStatus = "accepted"
	WebhookIgnored   WebhookEventStatus = "ignored"
	WebhookRejected  WebhookEventStatus = "rejected"
	WebhookDuplicate WebhookEventStatus = "duplicate"
)

type WebhookEvent struct {
	ID             string
	AppID          string
	DeliveryID     string
	Provider       string
	EventType      string
	Branch         string
	CommitSHA      string
	SignatureValid bool
	Status         WebhookEventStatus
	Reason         string
	DeploymentID   string
	ReceivedAt     time.Time
}

type JobStatus string

const (
	JobQueued    JobStatus = "queued"
	JobRunning   JobStatus = "running"
	JobCompleted JobStatus = "completed"
	JobFailed    JobStatus = "failed"
	JobCancelled JobStatus = "cancelled"
)

type DeploymentJob struct {
	ID           string
	AppID        string
	DeploymentID string
	TriggerType  TriggerType
	Status       JobStatus
	Attempts     int
	MaxAttempts  int
	LastError    string
	CreatedAt    time.Time
	StartedAt    *time.Time
	FinishedAt   *time.Time
}
