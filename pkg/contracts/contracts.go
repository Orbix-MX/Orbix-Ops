package contracts

import "time"

// ErrorResponse is the standard structured error payload returned by the Admin API.
type ErrorResponse struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

type HealthResponse struct {
	Status    string    `json:"status"`
	Version   string    `json:"version"`
	DBOK      bool      `json:"db_ok"`
	UptimeSec int64     `json:"uptime_sec"`
	Timestamp time.Time `json:"timestamp"`
}

type GPUInfoDTO struct {
	Index          int     `json:"index"`
	Name           string  `json:"name"`
	UtilizationPct float64 `json:"utilization_pct"`
	MemoryUsedMB   uint64  `json:"memory_used_mb"`
	MemoryTotalMB  uint64  `json:"memory_total_mb"`
	TemperatureC   float64 `json:"temperature_c"`
}

type SystemInfoResponse struct {
	Version           string       `json:"version"`
	Commit            string       `json:"commit"`
	BuildDate         string       `json:"build_date"`
	GoVersion         string       `json:"go_version"`
	OS                string       `json:"os"`
	Arch              string       `json:"arch"`
	Hostname          string       `json:"hostname"`
	DataDir           string       `json:"data_dir"`
	AdminAddr         string       `json:"admin_addr"`
	UptimeSec         int64        `json:"uptime_sec"`
	ApplicationCount  int64        `json:"application_count"`
	CPUCores          int          `json:"cpu_cores"`
	MemoryTotalBytes  uint64       `json:"memory_total_bytes"`
	MemoryUsedPercent float64      `json:"memory_used_percent"`
	DiskTotalBytes    uint64       `json:"disk_total_bytes"`
	DiskUsedPercent   float64      `json:"disk_used_percent"`
	GPUs              []GPUInfoDTO `json:"gpus,omitempty"`
}

type HealthCheckDTO struct {
	Path        string `json:"path"`
	IntervalSec int    `json:"interval_sec"`
	TimeoutSec  int    `json:"timeout_sec"`
	Retries     int    `json:"retries"`
}

type ValidationIssueDTO struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

type ApplicationDTO struct {
	ID                 string               `json:"id"`
	Name               string               `json:"name"`
	Description        string               `json:"description"`
	SourceType         string               `json:"source_type"`
	LocalPath          string               `json:"local_path,omitempty"`
	RepoURL            string               `json:"repo_url,omitempty"`
	Branch             string               `json:"branch,omitempty"`
	RuntimeType        string               `json:"runtime_type"`
	RuntimeVersion     string               `json:"runtime_version"`
	WorkingDir         string               `json:"working_dir"`
	InstallCmd         string               `json:"install_cmd"`
	BuildCmd           string               `json:"build_cmd"`
	StartCmd           string               `json:"start_cmd"`
	DeployStrategy     string               `json:"deploy_strategy"`
	DesiredPort        int                  `json:"desired_port"`
	HealthCheck        HealthCheckDTO       `json:"health_check"`
	RestartPolicy      string               `json:"restart_policy"`
	DesiredState       string               `json:"desired_state"`
	Status             string               `json:"status"`
	PID                int                  `json:"pid,omitempty"`
	Port               int                  `json:"port,omitempty"`
	ActiveDeploymentID string               `json:"active_deployment_id,omitempty"`
	AutoDeploy         bool                 `json:"auto_deploy"`
	KeepReleases       int                  `json:"keep_releases"`
	IsDraft            bool                 `json:"is_draft"`
	AgentLogAccess     bool                 `json:"agent_log_access"`
	DeployReady        bool                 `json:"deploy_ready"`
	ValidationErrors   []ValidationIssueDTO `json:"validation_errors,omitempty"`
	CreatedAt          time.Time            `json:"created_at"`
	UpdatedAt          time.Time            `json:"updated_at"`
}

type CreateApplicationRequest struct {
	Name           string          `json:"name"`
	Description    string          `json:"description,omitempty"`
	SourceType     string          `json:"source_type,omitempty"`
	LocalPath      string          `json:"local_path,omitempty"`
	RepoURL        string          `json:"repo_url,omitempty"`
	Branch         string          `json:"branch,omitempty"`
	RuntimeType    string          `json:"runtime_type,omitempty"`
	RuntimeVersion string          `json:"runtime_version,omitempty"`
	WorkingDir     string          `json:"working_dir,omitempty"`
	InstallCmd     string          `json:"install_cmd,omitempty"`
	BuildCmd       string          `json:"build_cmd,omitempty"`
	StartCmd       string          `json:"start_cmd,omitempty"`
	DeployStrategy string          `json:"deploy_strategy,omitempty"`
	DesiredPort    int             `json:"desired_port,omitempty"`
	HealthCheck    *HealthCheckDTO `json:"health_check,omitempty"`
	RestartPolicy  string          `json:"restart_policy,omitempty"`
	AutoDeploy     bool            `json:"auto_deploy,omitempty"`
	KeepReleases   int             `json:"keep_releases,omitempty"`
	IsDraft        bool            `json:"is_draft,omitempty"`
}

type UpdateApplicationRequest struct {
	Description    *string         `json:"description,omitempty"`
	SourceType     *string         `json:"source_type,omitempty"`
	LocalPath      *string         `json:"local_path,omitempty"`
	RepoURL        *string         `json:"repo_url,omitempty"`
	Branch         *string         `json:"branch,omitempty"`
	RuntimeType    *string         `json:"runtime_type,omitempty"`
	RuntimeVersion *string         `json:"runtime_version,omitempty"`
	WorkingDir     *string         `json:"working_dir,omitempty"`
	InstallCmd     *string         `json:"install_cmd,omitempty"`
	BuildCmd       *string         `json:"build_cmd,omitempty"`
	StartCmd       *string         `json:"start_cmd,omitempty"`
	DeployStrategy *string         `json:"deploy_strategy,omitempty"`
	DesiredPort    *int            `json:"desired_port,omitempty"`
	HealthCheck    *HealthCheckDTO `json:"health_check,omitempty"`
	RestartPolicy  *string         `json:"restart_policy,omitempty"`
	AutoDeploy     *bool           `json:"auto_deploy,omitempty"`
	KeepReleases   *int            `json:"keep_releases,omitempty"`
	IsDraft        *bool           `json:"is_draft,omitempty"`
}

type ApplicationListResponse struct {
	Items []ApplicationDTO `json:"items"`
	Total int              `json:"total"`
}

type EnvVarDTO struct {
	Key       string    `json:"key"`
	Value     string    `json:"value,omitempty"` // Always omitted for secrets.
	IsSecret  bool      `json:"is_secret"`
	UpdatedAt time.Time `json:"updated_at"`
}

type SetEnvVarRequest struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	IsSecret bool   `json:"is_secret"`
}

type EnvVarListResponse struct {
	Items []EnvVarDTO `json:"items"`
	Total int         `json:"total"`
}

type DeploymentDTO struct {
	ID            string     `json:"id"`
	AppID         string     `json:"app_id"`
	SequenceNum   int64      `json:"sequence_num"`
	CommitSHA     string     `json:"commit_sha"`
	CommitMessage string     `json:"commit_message"`
	TriggerType   string     `json:"trigger_type"`
	Status        string     `json:"status"`
	ReleaseDir    string     `json:"release_dir"`
	AssignedPort  int        `json:"assigned_port"`
	ErrorMessage  string     `json:"error_message,omitempty"`
	LogPath       string     `json:"log_path,omitempty"`
	StartedAt     *time.Time `json:"started_at,omitempty"`
	FinishedAt    *time.Time `json:"finished_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

type DeploymentListResponse struct {
	Items []DeploymentDTO `json:"items"`
	Total int             `json:"total"`
}

type ProcessInstanceDTO struct {
	ID           string     `json:"id"`
	AppID        string     `json:"app_id"`
	DeploymentID string     `json:"deployment_id"`
	PID          int        `json:"pid"`
	Port         int        `json:"port"`
	Status       string     `json:"status"`
	RestartCount int        `json:"restart_count"`
	StartedAt    time.Time  `json:"started_at"`
	StoppedAt    *time.Time `json:"stopped_at,omitempty"`
}

type ProcessMetricsDTO struct {
	AppID        string  `json:"app_id"`
	DeploymentID string  `json:"deployment_id,omitempty"`
	PID          int     `json:"pid"`
	Port         int     `json:"port"`
	Status       string  `json:"status"`
	RestartCount int     `json:"restart_count"`
	UptimeSec    int64   `json:"uptime_sec"`
	CPUPercent   float64 `json:"cpu_percent"`
	MemoryBytes  uint64  `json:"memory_bytes"`
}

type LogEntryDTO struct {
	Timestamp time.Time `json:"timestamp"`
	Stream    string    `json:"stream"`
	Message   string    `json:"message"`
}

type LogTailResponse struct {
	AppID string        `json:"app_id"`
	Items []LogEntryDTO `json:"items"`
}

type DomainDTO struct {
	ID                 string    `json:"id"`
	AppID              string    `json:"app_id"`
	Hostname           string    `json:"hostname"`
	ExposeMode         string    `json:"expose_mode"`
	DNSProvider        string    `json:"dns_provider,omitempty"`
	PublicIP           string    `json:"public_ip,omitempty"`
	CloudflareZoneID   string    `json:"cloudflare_zone_id,omitempty"`
	CloudflareRecordID string    `json:"cloudflare_record_id,omitempty"`
	TunnelRouteStatus  string    `json:"tunnel_route_status"`
	TLSVerified        bool      `json:"tls_verified"`
	LastError          string    `json:"last_error,omitempty"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

type AddDomainRequest struct {
	App        string `json:"app"`
	Hostname   string `json:"hostname"`
	ExposeMode string `json:"expose_mode,omitempty"`
	LocalOnly  bool   `json:"local_only,omitempty"`
}

type DomainListResponse struct {
	Items []DomainDTO `json:"items"`
	Total int         `json:"total"`
}

type GoDaddySetupRequest struct {
	APIKey    string `json:"api_key,omitempty"`
	APISecret string `json:"api_secret,omitempty"`
	PublicIP  string `json:"public_ip,omitempty"`
}

type GoDaddyStatusDTO struct {
	APIConfigured bool   `json:"api_configured"`
	PublicIP      string `json:"public_ip,omitempty"`
	DetectedIP    string `json:"detected_ip,omitempty"`
}

// NginxSetupRequest enables/disables and configures the Linux Nginx bridge
// (POST /api/v1/proxy/nginx/setup). Installer-owned paths (sites dir, trigger
// and status files, reload mode) are intentionally not accepted here.
type NginxSetupRequest struct {
	Enabled          bool   `json:"enabled"`
	TLSMode          string `json:"tls_mode"` // none | certbot | wildcard
	CertbotEmail     string `json:"certbot_email,omitempty"`
	WildcardCertPath string `json:"wildcard_cert_path,omitempty"`
	WildcardKeyPath  string `json:"wildcard_key_path,omitempty"`
}

// NginxStatusDTO reports the Nginx bridge state. Key paths are never echoed.
type NginxStatusDTO struct {
	Supported       bool     `json:"supported"` // false on non-Linux hosts
	Enabled         bool     `json:"enabled"`
	BridgeInstalled bool     `json:"bridge_installed"`
	ReloadMode      string   `json:"reload_mode,omitempty"`
	SitesDir        string   `json:"sites_dir,omitempty"`
	TLSMode         string   `json:"tls_mode"`
	CertbotEmail    string   `json:"certbot_email,omitempty"`
	CertbotFound    bool     `json:"certbot_found"`
	NginxVersion    string   `json:"nginx_version,omitempty"`
	ManagedSites    []string `json:"managed_sites"`
	LastReloadAt    string   `json:"last_reload_at,omitempty"` // RFC3339
	LastError       string   `json:"last_error,omitempty"`
	BootstrapHint   string   `json:"bootstrap_hint,omitempty"` // exact command to run when bridge is missing
}

// ProxyStatusDTO combines the embedded Caddy edge and the Nginx bridge (GET /api/v1/proxy/status).
type ProxyStatusDTO struct {
	CaddyRunning    bool           `json:"caddy_running"`
	CaddyProxyAddr  string         `json:"caddy_proxy_addr,omitempty"`
	CaddyRouteCount int            `json:"caddy_route_count"`
	Nginx           NginxStatusDTO `json:"nginx"`
}

type TunnelSetupRequest struct {
	AccountID  string `json:"account_id"`
	APIToken   string `json:"api_token"`
	TunnelName string `json:"tunnel_name,omitempty"`
	TunnelID   string `json:"tunnel_id,omitempty"`
}

type TunnelStatusDTO struct {
	Configured         bool   `json:"configured"`
	AccountID          string `json:"account_id,omitempty"`
	TunnelID           string `json:"tunnel_id,omitempty"`
	TunnelName         string `json:"tunnel_name,omitempty"`
	RemoteStatus       string `json:"remote_status,omitempty"`
	Connections        int    `json:"connections"`
	CloudflaredRunning bool   `json:"cloudflared_running"`
	CloudflaredPID     int    `json:"cloudflared_pid,omitempty"`
	CaddyRunning       bool   `json:"caddy_running"`
	CaddyProxyAddr     string `json:"caddy_proxy_addr,omitempty"`
	CaddyRouteCount    int    `json:"caddy_route_count"`
}

type RollbackRequest struct {
	DeploymentID string `json:"deployment_id,omitempty"`
}

type ConfigureWebhookRequest struct {
	Secret          string `json:"secret,omitempty"`
	AutoDeploy      bool   `json:"auto_deploy"`
	WebhookHostname string `json:"webhook_hostname,omitempty"`
	// WatchPaths: nil keeps the current filter; an empty list clears it (deploy on every push).
	WatchPaths *[]string `json:"watch_paths,omitempty"`
}

type ConfigureWebhookResponse struct {
	AppID             string   `json:"app_id"`
	AppName           string   `json:"app_name"`
	Configured        bool     `json:"configured"`
	AutoDeploy        bool     `json:"auto_deploy"`
	EndpointPath      string   `json:"endpoint_path"`
	AzureEndpointPath string   `json:"azure_endpoint_path"`
	WebhookSecret     string   `json:"webhook_secret"`
	WebhookHostname   string   `json:"webhook_hostname,omitempty"`
	WatchPaths        []string `json:"watch_paths"`
}

// SetWebhookWatchPathsRequest replaces an app's webhook path filter without rotating its secret.
// An empty list clears the filter (every push to the branch deploys).
type SetWebhookWatchPathsRequest struct {
	WatchPaths []string `json:"watch_paths"`
}

type WebhookWatchPathsResponse struct {
	AppID      string   `json:"app_id"`
	AppName    string   `json:"app_name"`
	WatchPaths []string `json:"watch_paths"`
}

type WebhookEventDTO struct {
	ID             string    `json:"id"`
	DeliveryID     string    `json:"delivery_id"`
	EventType      string    `json:"event_type"`
	Branch         string    `json:"branch,omitempty"`
	CommitSHA      string    `json:"commit_sha,omitempty"`
	SignatureValid bool      `json:"signature_valid"`
	Status         string    `json:"status"`
	Reason         string    `json:"reason,omitempty"`
	ReceivedAt     time.Time `json:"received_at"`
}

type WebhookStatusResponse struct {
	AppID             string            `json:"app_id"`
	AppName           string            `json:"app_name"`
	Configured        bool              `json:"configured"`
	AutoDeploy        bool              `json:"auto_deploy"`
	EndpointPath      string            `json:"endpoint_path"`
	AzureEndpointPath string            `json:"azure_endpoint_path"`
	WatchPaths        []string          `json:"watch_paths"`
	RecentEvents      []WebhookEventDTO `json:"recent_events"`
}

type SetGitTokenRequest struct {
	Token string `json:"token"`
}

type GitTokenStatusResponse struct {
	Configured bool `json:"configured"`
}

type RuntimeInfoDTO struct {
	Type      string `json:"type"`
	Available bool   `json:"available"`
	Detail    string `json:"detail"`
}

type RuntimeListResponse struct {
	Items []RuntimeInfoDTO `json:"items"`
	Total int              `json:"total"`
}

type BackupRequest struct {
	OutputPath string `json:"output_path,omitempty"`
}

type BackupResponse struct {
	Path      string    `json:"path"`
	SizeBytes int64     `json:"size_bytes"`
	CreatedAt time.Time `json:"created_at"`
}

type UpdatePolicyDTO struct {
	Repo             string `json:"repo"`
	Mode             string `json:"mode"`    // manual | auto | disabled
	Channel          string `json:"channel"` // stable | prerelease
	CheckIntervalSec int    `json:"check_interval_sec"`
}

type ReleaseInfoDTO struct {
	TagName        string    `json:"tag_name"`
	Version        string    `json:"version"`
	Name           string    `json:"name"`
	Body           string    `json:"body,omitempty"`
	HTMLURL        string    `json:"html_url,omitempty"`
	PublishedAt    time.Time `json:"published_at"`
	Prerelease     bool      `json:"prerelease"`
	AssetName      string    `json:"asset_name"`
	AssetSize      int64     `json:"asset_size"`
	ExpectedSHA256 string    `json:"expected_sha256,omitempty"`
}

type UpdateStatusDTO struct {
	CurrentVersion  string          `json:"current_version"`
	Commit          string          `json:"commit"`
	OS              string          `json:"os"`
	Arch            string          `json:"arch"`
	InstallDir      string          `json:"install_dir,omitempty"`
	Policy          UpdatePolicyDTO `json:"policy"`
	TokenConfigured bool            `json:"token_configured"`
	State           string          `json:"state"`
	UpdateAvailable bool            `json:"update_available"`
	Latest          *ReleaseInfoDTO `json:"latest,omitempty"`
	StagedVersion   string          `json:"staged_version,omitempty"`
	StagedDir       string          `json:"staged_dir,omitempty"`
	StagedSHA256    string          `json:"staged_sha256,omitempty"`
	StagedBinaries  []string        `json:"staged_binaries,omitempty"`
	ApplyMode       string          `json:"apply_mode"`
	CanSelfApply    bool            `json:"can_self_apply"`
	ManualCommand   string          `json:"manual_command,omitempty"`
	RestartRequired bool            `json:"restart_required"`
	LastCheckedAt   *time.Time      `json:"last_checked_at,omitempty"`
	LastAppliedAt   *time.Time      `json:"last_applied_at,omitempty"`
	LastError       string          `json:"last_error,omitempty"`
}

type UpdateConfigRequest struct {
	Repo             *string `json:"repo,omitempty"`
	Mode             *string `json:"mode,omitempty"`
	Channel          *string `json:"channel,omitempty"`
	CheckIntervalSec *int    `json:"check_interval_sec,omitempty"`
	GitHubToken      *string `json:"github_token,omitempty"`
	ClearToken       bool    `json:"clear_token,omitempty"`
}

type ApplyUpdateRequest struct {
	TargetVersion string `json:"target_version,omitempty"`
	StageOnly     bool   `json:"stage_only,omitempty"`
	Restart       *bool  `json:"restart,omitempty"`
}

type UpdateApplyResponse struct {
	Status          UpdateStatusDTO `json:"status"`
	ApplyMode       string          `json:"apply_mode"`
	InstalledDir    string          `json:"installed_dir,omitempty"`
	ReplacedFiles   []string        `json:"replaced_files,omitempty"`
	ManualCommand   string          `json:"manual_command,omitempty"`
	RestartRequired bool            `json:"restart_required"`
	RestartIssued   bool            `json:"restart_issued"`
}

// AgentLogAccessRequest toggles the per-app MCP log access flag. Enabled is a pointer so a
// missing field is rejected instead of silently disabling access.
type AgentLogAccessRequest struct {
	Enabled *bool `json:"enabled"`
}

type AgentTokenDTO struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Scopes     []string   `json:"scopes"`
	AllApps    bool       `json:"all_apps"`
	Apps       []string   `json:"apps"`   // application names (ID when the app no longer exists); empty when all_apps
	Status     string     `json:"status"` // active, expired, revoked
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
}

type AgentTokenListResponse struct {
	Items []AgentTokenDTO `json:"items"`
	Total int             `json:"total"`
}

type CreateAgentTokenRequest struct {
	Name          string   `json:"name"`
	Apps          []string `json:"apps"`                      // application names or IDs, or exactly ["*"]
	ExpiresInDays int      `json:"expires_in_days,omitempty"` // 0 = 90 days; max 365
}

// CreateAgentTokenResponse is the only response that ever carries the plaintext token.
type CreateAgentTokenResponse struct {
	Token     AgentTokenDTO `json:"token"`
	Plaintext string        `json:"plaintext"`
}

type AgentSessionDTO struct {
	ID             string         `json:"id"`
	TokenID        string         `json:"token_id"`
	TokenName      string         `json:"token_name"`
	ClientName     string         `json:"client_name"` // empty = unidentified client
	ClientVersion  string         `json:"client_version"`
	RemoteAddr     string         `json:"remote_addr"`
	Connected      bool           `json:"connected"`
	ConnectedAt    time.Time      `json:"connected_at"`
	LastActivityAt time.Time      `json:"last_activity_at"`
	CallsByTool    map[string]int `json:"calls_by_tool"`
	AppsRead       []string       `json:"apps_read"`
	OpenFollows    int            `json:"open_follows"`
}

// AgentActivityDTO aggregates the last 24 hours of audited MCP reads for one token.
type AgentActivityDTO struct {
	TokenID        string    `json:"token_id"`
	TokenName      string    `json:"token_name"`
	Calls          int       `json:"calls"`
	Entries        int       `json:"entries"`
	Apps           []string  `json:"apps"`
	LastActivityAt time.Time `json:"last_activity_at"`
}

type AgentSessionListResponse struct {
	MCPEnabled     bool               `json:"mcp_enabled"`
	Items          []AgentSessionDTO  `json:"items"`
	ConnectedCount int                `json:"connected_count"`
	Activity       []AgentActivityDTO `json:"activity"`
}
