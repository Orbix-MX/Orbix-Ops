package core

import (
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type SourceType string

const (
	SourceGit   SourceType = "git"
	SourceLocal SourceType = "local"
)

type RuntimeType string

const (
	RuntimeAuto   RuntimeType = "auto"
	RuntimePython RuntimeType = "python"
	RuntimeNode   RuntimeType = "node"
	RuntimeGo     RuntimeType = "go"
)

type DeployStrategy string

const (
	StrategyBlueGreen DeployStrategy = "blue-green"
	StrategyRecreate  DeployStrategy = "recreate"
)

type RestartPolicy string

const (
	RestartAlways    RestartPolicy = "always"
	RestartOnFailure RestartPolicy = "on-failure"
	RestartNever     RestartPolicy = "never"
)

type DesiredState string

const (
	DesiredStateRunning DesiredState = "running"
	DesiredStateStopped DesiredState = "stopped"
)

var appNameRegexp = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

type HealthCheckConfig struct {
	Path        string
	IntervalSec int
	TimeoutSec  int
	Retries     int
}

// Application represents the desired configuration of a managed application.
// Observed runtime state (live PIDs, real memory usage, health checks) is stored separately.
type Application struct {
	ID                 string
	Name               string
	Description        string
	SourceType         SourceType
	LocalPath          string
	RepoURL            string
	Branch             string
	RuntimeType        RuntimeType
	RuntimeVersion     string
	WorkingDir         string
	InstallCmd         string
	BuildCmd           string
	StartCmd           string
	DeployStrategy     DeployStrategy
	DesiredPort        int
	HealthCheck        HealthCheckConfig
	RestartPolicy      RestartPolicy
	DesiredState       DesiredState
	ActiveDeploymentID string
	AutoDeploy         bool
	// WatchPaths limits webhook auto-deploys to pushes touching these repo-relative patterns.
	// Empty means every push to Branch deploys. See MatchesWatchPaths.
	WatchPaths         []string
	KeepReleases       int
	IsDraft            bool
	// AgentLogAccess lets AI agents read this app's logs over MCP. Off by default; it never
	// affects the CLI, desktop or Web UI.
	AgentLogAccess     bool
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// ApplyDefaults populates safe defaults for unset optional fields.
func (a *Application) ApplyDefaults() {
	a.Name = strings.TrimSpace(strings.ToLower(a.Name))
	a.Description = strings.TrimSpace(a.Description)
	a.SourceType = SourceType(strings.TrimSpace(strings.ToLower(string(a.SourceType))))
	a.LocalPath = strings.TrimSpace(a.LocalPath)
	a.RepoURL = strings.TrimSpace(a.RepoURL)
	a.Branch = strings.TrimSpace(a.Branch)

	if a.SourceType == "" {
		if a.LocalPath != "" && a.RepoURL == "" {
			a.SourceType = SourceLocal
		} else {
			a.SourceType = SourceGit
		}
	}

	if a.SourceType == SourceLocal {
		if a.LocalPath != "" {
			a.LocalPath = filepath.Clean(a.LocalPath)
		}
		a.Branch = ""
	} else if a.SourceType == SourceGit {
		if a.Branch == "" {
			a.Branch = "main"
		}
	}
	if a.RuntimeType == "" {
		a.RuntimeType = RuntimeAuto
	}
	a.RuntimeVersion = strings.TrimSpace(a.RuntimeVersion)
	a.WorkingDir = strings.TrimSpace(a.WorkingDir)
	if a.WorkingDir == "" {
		a.WorkingDir = "."
	}
	if a.DeployStrategy == "" {
		a.DeployStrategy = StrategyBlueGreen
	}
	if a.HealthCheck.Path == "" {
		a.HealthCheck.Path = "/health"
	}
	if a.HealthCheck.IntervalSec == 0 {
		a.HealthCheck.IntervalSec = 10
	}
	if a.HealthCheck.TimeoutSec == 0 {
		a.HealthCheck.TimeoutSec = 5
	}
	if a.HealthCheck.Retries == 0 {
		a.HealthCheck.Retries = 3
	}
	if a.RestartPolicy == "" {
		a.RestartPolicy = RestartOnFailure
	}
	if a.DesiredState == "" || a.IsDraft {
		a.DesiredState = DesiredStateStopped
	}
	if a.KeepReleases == 0 {
		a.KeepReleases = 3
	}
}

// IsLocalSource reports whether the application deploys from a local host folder rather than Git.
func (a Application) IsLocalSource() bool {
	return a.SourceType == SourceLocal
}

// ValidationIssues evaluates all domain invariants required before an application can be finalized or deployed.
func (a Application) ValidationIssues() []ValidationIssue {
	var issues []ValidationIssue
	add := func(field, msg string) {
		issues = append(issues, ValidationIssue{Field: field, Message: msg})
	}
	addErr := func(err error) {
		if err == nil {
			return
		}
		if ve, ok := err.(ValidationError); ok {
			add(ve.Field, ve.Message)
		} else {
			add("", err.Error())
		}
	}

	if !appNameRegexp.MatchString(a.Name) {
		add("name", "must be 1-63 lowercase alphanumeric characters or hyphens, starting and ending with alphanumeric")
	}

	switch a.SourceType {
	case SourceGit:
		addErr(validateRepoURL(a.RepoURL))
		if a.LocalPath != "" {
			add("local_path", "must be empty when source_type is git")
		}
		if a.Branch == "" || strings.ContainsAny(a.Branch, " \t\r\n") || strings.HasPrefix(a.Branch, "-") {
			add("branch", "invalid git branch name")
		}
	case SourceLocal:
		addErr(validateLocalPath(a.LocalPath))
		if a.RepoURL != "" {
			add("repo_url", "must be empty when source_type is local")
		}
		if a.AutoDeploy {
			add("auto_deploy", "webhooks and auto_deploy are not supported for local folder applications")
		}
	default:
		add("source_type", "must be one of: git, local")
	}

	switch a.RuntimeType {
	case RuntimeAuto, RuntimePython, RuntimeGo, RuntimeNode:
	default:
		add("runtime_type", "must be one of: auto, python, go, node")
	}

	addErr(validateWorkingDir(a.WorkingDir))

	switch a.DeployStrategy {
	case StrategyBlueGreen, StrategyRecreate:
	default:
		add("deploy_strategy", "must be one of: blue-green, recreate")
	}

	if a.DesiredPort < 0 || a.DesiredPort > 65535 {
		add("desired_port", "must be 0 (auto) or between 1 and 65535")
	}

	if !strings.HasPrefix(a.HealthCheck.Path, "/") {
		add("health_check.path", "must start with '/'")
	}
	if a.HealthCheck.IntervalSec <= 0 || a.HealthCheck.IntervalSec > 3600 {
		add("health_check.interval_sec", "must be between 1 and 3600")
	}
	if a.HealthCheck.TimeoutSec <= 0 || a.HealthCheck.TimeoutSec > 300 {
		add("health_check.timeout_sec", "must be between 1 and 300")
	}
	if a.HealthCheck.Retries <= 0 || a.HealthCheck.Retries > 30 {
		add("health_check.retries", "must be between 1 and 30")
	}

	switch a.RestartPolicy {
	case RestartAlways, RestartOnFailure, RestartNever:
	default:
		add("restart_policy", "must be one of: always, on-failure, never")
	}

	switch a.DesiredState {
	case DesiredStateRunning, DesiredStateStopped:
	default:
		add("desired_state", "must be one of: running, stopped")
	}

	if a.KeepReleases < 1 || a.KeepReleases > 50 {
		add("keep_releases", "must be between 1 and 50")
	}

	return issues
}

// Validate enforces domain invariants and security boundaries (no creds in repo URL, no path traversal).
func (a Application) Validate() error {
	if issues := a.ValidationIssues(); len(issues) > 0 {
		return NewValidationError(issues[0].Field, issues[0].Message)
	}
	return nil
}

// ValidateDraft enforces minimal persistence and security invariants so an incomplete application
// can be saved safely as a draft without allowing embedded secrets, path traversal, or invalid DB enums.
func (a Application) ValidateDraft() error {
	if !appNameRegexp.MatchString(a.Name) {
		return NewValidationError("name", "must be 1-63 lowercase alphanumeric characters or hyphens, starting and ending with alphanumeric")
	}

	switch a.SourceType {
	case SourceGit, SourceLocal:
	default:
		return NewValidationError("source_type", "must be one of: git, local")
	}

	if a.RepoURL != "" {
		if u, err := url.Parse(a.RepoURL); err == nil && u.User != nil {
			return NewValidationError("repo_url", "must not contain embedded credentials; store tokens in Secret Manager")
		}
	}
	if strings.ContainsRune(a.LocalPath, 0) {
		return NewValidationError("local_path", "contains invalid null character")
	}

	switch a.RuntimeType {
	case RuntimeAuto, RuntimePython, RuntimeGo, RuntimeNode:
	default:
		return NewValidationError("runtime_type", "must be one of: auto, python, go, node")
	}

	if err := validateWorkingDir(a.WorkingDir); err != nil {
		return err
	}

	switch a.DeployStrategy {
	case StrategyBlueGreen, StrategyRecreate:
	default:
		return NewValidationError("deploy_strategy", "must be one of: blue-green, recreate")
	}

	if a.DesiredPort < 0 || a.DesiredPort > 65535 {
		return NewValidationError("desired_port", "must be 0 (auto) or between 1 and 65535")
	}

	if a.HealthCheck.IntervalSec <= 0 || a.HealthCheck.IntervalSec > 3600 {
		return NewValidationError("health_check.interval_sec", "must be between 1 and 3600")
	}
	if a.HealthCheck.TimeoutSec <= 0 || a.HealthCheck.TimeoutSec > 300 {
		return NewValidationError("health_check.timeout_sec", "must be between 1 and 300")
	}
	if a.HealthCheck.Retries <= 0 || a.HealthCheck.Retries > 30 {
		return NewValidationError("health_check.retries", "must be between 1 and 30")
	}

	switch a.RestartPolicy {
	case RestartAlways, RestartOnFailure, RestartNever:
	default:
		return NewValidationError("restart_policy", "must be one of: always, on-failure, never")
	}

	if a.DesiredState != DesiredStateStopped {
		return NewValidationError("desired_state", "draft applications must remain stopped")
	}

	if a.KeepReleases < 1 || a.KeepReleases > 50 {
		return NewValidationError("keep_releases", "must be between 1 and 50")
	}

	return nil
}

func validateRepoURL(raw string) error {
	if raw == "" {
		return NewValidationError("repo_url", "is required")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return NewValidationError("repo_url", "must be a valid URL")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return NewValidationError("repo_url", "scheme must be https or http")
	}
	if u.Host == "" {
		return NewValidationError("repo_url", "must include a host")
	}
	if u.User != nil {
		return NewValidationError("repo_url", "must not contain embedded credentials; store tokens in Secret Manager")
	}
	return nil
}

func validateLocalPath(raw string) error {
	if raw == "" {
		return NewValidationError("local_path", "is required when source_type is local")
	}
	if strings.ContainsRune(raw, 0) {
		return NewValidationError("local_path", "contains invalid null character")
	}
	if !filepath.IsAbs(raw) {
		return NewValidationError("local_path", "must be an absolute directory path on the host")
	}
	return nil
}

func validateWorkingDir(dir string) error {
	if dir == "" || dir == "." {
		return nil
	}
	normalized := strings.ReplaceAll(dir, "\\", "/")
	if strings.HasPrefix(normalized, "/") || strings.Contains(normalized, ":") {
		return NewValidationError("working_dir", "must be a relative path inside the repository")
	}
	cleaned := path.Clean(normalized)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return NewValidationError("working_dir", "path traversal outside repository root is forbidden")
	}
	return nil
}
