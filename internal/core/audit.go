package core

import "time"

type AuditOutcome string

const (
	AuditSuccess AuditOutcome = "success"
	AuditFailure AuditOutcome = "failure"
)

type AuditEvent struct {
	ID           string
	Actor        string
	Action       string
	ResourceType string
	ResourceID   string
	Outcome      AuditOutcome
	MetadataJSON string
	CreatedAt    time.Time
}
