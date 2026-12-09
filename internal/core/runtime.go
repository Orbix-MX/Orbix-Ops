package core

import "time"

// LaunchSpec is the OS-agnostic command specification emitted by a Runtime Engine
// and executed/supervised exclusively by the Process Manager (see ADR-0004).
type LaunchSpec struct {
	Command string
	Args    []string
	WorkDir string
	Env     map[string]string
}

type ProcessStatus string

const (
	ProcessStarting ProcessStatus = "starting"
	ProcessRunning  ProcessStatus = "running"
	ProcessStopping ProcessStatus = "stopping"
	ProcessStopped  ProcessStatus = "stopped"
	ProcessCrashed  ProcessStatus = "crashed"
)

type ProcessInstance struct {
	ID                  string
	AppID               string
	DeploymentID        string
	PID                 int
	Port                int
	Status              ProcessStatus
	RestartCount        int
	StartedAt           time.Time
	StoppedAt           *time.Time
	LastHealthStatus    string
	LastHealthCheckedAt *time.Time
}

type ProcessMetrics struct {
	AppID        string
	DeploymentID string
	PID          int
	Port         int
	Status       ProcessStatus
	RestartCount int
	UptimeSec    int64
	CPUPercent   float64
	MemoryBytes  uint64
}
