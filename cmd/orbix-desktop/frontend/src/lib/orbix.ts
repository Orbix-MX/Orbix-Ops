// TypeScript contract types & typed bridge to Wails v2 Go DesktopApp bindings.

export interface ConnectionInfo {
  connected: boolean;
  data_dir: string;
  admin_addr: string;
  error?: string;
}

export interface HealthResponse {
  status: string;
  version: string;
  db_ok: boolean;
  uptime_sec: number;
  timestamp: string;
}

export interface GPUInfoDTO {
  index: number;
  name: string;
  utilization_pct: number;
  memory_used_mb: number;
  memory_total_mb: number;
  temperature_c: number;
}

export interface SystemInfoResponse {
  version: string;
  commit: string;
  build_date: string;
  go_version: string;
  os: string;
  arch: string;
  hostname: string;
  data_dir: string;
  admin_addr: string;
  uptime_sec: number;
  application_count: number;
  cpu_cores: number;
  memory_total_bytes: number;
  memory_used_percent: number;
  disk_total_bytes: number;
  disk_used_percent: number;
  gpus?: GPUInfoDTO[];
}

export interface HealthCheckDTO {
  path: string;
  interval_sec: number;
  timeout_sec: number;
  retries: number;
}

export interface ValidationIssueDTO {
  field: string;
  message: string;
}

export interface ApplicationDTO {
  id: string;
  name: string;
  description: string;
  source_type?: "git" | "local" | string;
  local_path?: string;
  repo_url?: string;
  branch?: string;
  runtime_type: string;
  runtime_version: string;
  working_dir: string;
  install_cmd: string;
  build_cmd: string;
  start_cmd: string;
  deploy_strategy: string;
  desired_port: number;
  health_check: HealthCheckDTO;
  restart_policy: string;
  desired_state: string;
  status: string;
  pid?: number;
  port?: number;
  active_deployment_id?: string;
  auto_deploy: boolean;
  keep_releases: number;
  is_draft?: boolean;
  deploy_ready?: boolean;
  validation_errors?: ValidationIssueDTO[];
  created_at: string;
  updated_at: string;
}

export interface CreateApplicationRequest {
  name: string;
  description?: string;
  source_type?: "git" | "local";
  local_path?: string;
  repo_url?: string;
  branch?: string;
  runtime_type?: string;
  runtime_version?: string;
  working_dir?: string;
  install_cmd?: string;
  build_cmd?: string;
  start_cmd?: string;
  deploy_strategy?: string;
  desired_port?: number;
  health_check?: Partial<HealthCheckDTO>;
  restart_policy?: string;
  auto_deploy?: boolean;
  keep_releases?: number;
  is_draft?: boolean;
}

export interface UpdateApplicationRequest {
  description?: string;
  source_type?: "git" | "local";
  local_path?: string;
  repo_url?: string;
  branch?: string;
  runtime_type?: string;
  runtime_version?: string;
  working_dir?: string;
  install_cmd?: string;
  build_cmd?: string;
  start_cmd?: string;
  deploy_strategy?: string;
  desired_port?: number;
  health_check?: Partial<HealthCheckDTO>;
  restart_policy?: string;
  auto_deploy?: boolean;
  keep_releases?: number;
  is_draft?: boolean;
}

export interface DeploymentDTO {
  id: string;
  app_id: string;
  sequence_num: number;
  commit_sha: string;
  commit_message: string;
  trigger_type: string;
  status: string;
  release_dir: string;
  assigned_port: number;
  error_message?: string;
  started_at?: string;
  finished_at?: string;
  created_at: string;
}

export interface EnvVarDTO {
  key: string;
  value?: string;
  is_secret: boolean;
  updated_at: string;
}

export interface DomainDTO {
  id: string;
  app_id: string;
  hostname: string;
  expose_mode: string;
  dns_provider?: string;
  public_ip?: string;
  cloudflare_zone_id?: string;
  cloudflare_record_id?: string;
  tunnel_route_status: string;
  tls_verified: boolean;
  last_error?: string;
  created_at: string;
}

export interface GoDaddyStatusDTO {
  api_configured: boolean;
  public_ip?: string;
  detected_ip?: string;
}

export interface TunnelStatusDTO {
  configured: boolean;
  account_id?: string;
  tunnel_id?: string;
  tunnel_name?: string;
  remote_status?: string;
  connections: number;
  cloudflared_running: boolean;
  cloudflared_pid?: number;
  caddy_running: boolean;
  caddy_proxy_addr?: string;
  caddy_route_count: number;
}

export interface ProcessMetricsDTO {
  app_id: string;
  deployment_id?: string;
  pid: number;
  port: number;
  status: string;
  restart_count: number;
  uptime_sec: number;
  cpu_percent: number;
  memory_bytes: number;
}

export interface LogEntryDTO {
  timestamp: string;
  stream: string;
  message: string;
}

export interface RuntimeInfoDTO {
  type: string;
  available: boolean;
  detail: string;
}

export interface WebhookEventDTO {
  id: string;
  delivery_id: string;
  event_type: string;
  branch?: string;
  commit_sha?: string;
  signature_valid: boolean;
  status: string;
  reason?: string;
  received_at: string;
}

export interface WebhookStatusResponse {
  app_id: string;
  app_name: string;
  configured: boolean;
  auto_deploy: boolean;
  endpoint_path: string;
  azure_endpoint_path: string;
  recent_events: WebhookEventDTO[];
}

export interface ConfigureWebhookResponse {
  app_id: string;
  app_name: string;
  configured: boolean;
  auto_deploy: boolean;
  endpoint_path: string;
  azure_endpoint_path: string;
  webhook_secret: string;
  webhook_hostname?: string;
}

export interface DesktopBuildInfo {
  version: string;
  commit: string;
  build_date: string;
  os: string;
  arch: string;
}

export interface UpdatePolicyDTO {
  repo: string;
  mode: "manual" | "auto" | "disabled" | string;
  channel: "stable" | "prerelease" | string;
  check_interval_sec: number;
}

export interface ReleaseInfoDTO {
  tag_name: string;
  version: string;
  name: string;
  body?: string;
  html_url?: string;
  published_at: string;
  prerelease: boolean;
  asset_name: string;
  asset_size: number;
  expected_sha256?: string;
}

export interface UpdateStatusDTO {
  current_version: string;
  commit: string;
  os: string;
  arch: string;
  install_dir?: string;
  policy: UpdatePolicyDTO;
  token_configured: boolean;
  state: string;
  update_available: boolean;
  latest?: ReleaseInfoDTO;
  staged_version?: string;
  staged_dir?: string;
  staged_sha256?: string;
  staged_binaries?: string[];
  apply_mode: string;
  can_self_apply: boolean;
  manual_command?: string;
  restart_required: boolean;
  last_checked_at?: string;
  last_applied_at?: string;
  last_error?: string;
}

export interface UpdateConfigRequest {
  repo?: string;
  mode?: string;
  channel?: string;
  check_interval_sec?: number;
  github_token?: string;
  clear_token?: boolean;
}

export interface ApplyUpdateRequest {
  target_version?: string;
  stage_only?: boolean;
  restart?: boolean;
}

export interface UpdateApplyResponse {
  status: UpdateStatusDTO;
  apply_mode: string;
  installed_dir?: string;
  replaced_files?: string[];
  manual_command?: string;
  restart_required: boolean;
  restart_issued: boolean;
}

interface WailsDesktopApp {
  GetConnectionInfo(): Promise<ConnectionInfo>;
  Reconnect(dataDir: string, adminAddr: string): Promise<ConnectionInfo>;
  GetHealth(): Promise<HealthResponse>;
  GetSystemInfo(): Promise<SystemInfoResponse>;
  ListRuntimes(): Promise<{ items: RuntimeInfoDTO[]; total: number }>;
  ListApps(): Promise<{ items: ApplicationDTO[]; total: number }>;
  GetApp(idOrName: string): Promise<ApplicationDTO>;
  SelectDirectory(title: string): Promise<string>;
  CreateApp(req: CreateApplicationRequest): Promise<ApplicationDTO>;
  UpdateApp(idOrName: string, req: UpdateApplicationRequest): Promise<ApplicationDTO>;
  DeleteApp(idOrName: string): Promise<void>;
  DeployApp(idOrName: string): Promise<DeploymentDTO>;
  ListDeployments(idOrName: string, limit: number): Promise<{ items: DeploymentDTO[]; total: number }>;
  RollbackApp(idOrName: string, targetDeploymentID: string): Promise<DeploymentDTO>;
  CancelDeployment(deploymentID: string): Promise<DeploymentDTO>;
  StartApp(idOrName: string): Promise<unknown>;
  StopApp(idOrName: string): Promise<void>;
  RestartApp(idOrName: string): Promise<unknown>;
  GetAppMetrics(idOrName: string): Promise<ProcessMetricsDTO>;
  ListEnv(idOrName: string): Promise<{ items: EnvVarDTO[]; total: number }>;
  SetEnv(idOrName: string, req: { key: string; value: string; is_secret: boolean }): Promise<EnvVarDTO>;
  DeleteEnv(idOrName: string, key: string): Promise<void>;
  GetAppGitTokenStatus(idOrName: string): Promise<{ configured: boolean }>;
  SetAppGitToken(idOrName: string, token: string): Promise<{ configured: boolean }>;
  DeleteAppGitToken(idOrName: string): Promise<void>;
  ListDomains(appFilter: string): Promise<{ items: DomainDTO[]; total: number }>;
  AddDomain(req: { app: string; hostname: string; expose_mode?: string; local_only?: boolean }): Promise<DomainDTO>;
  RemoveDomain(hostname: string): Promise<void>;
  GetTunnelStatus(): Promise<TunnelStatusDTO>;
  SetupTunnel(req: { account_id: string; api_token: string; tunnel_name?: string; tunnel_id?: string }): Promise<TunnelStatusDTO>;
  GetGoDaddyStatus(): Promise<GoDaddyStatusDTO>;
  SetupGoDaddy(req: { api_key?: string; api_secret?: string; public_ip?: string }): Promise<GoDaddyStatusDTO>;
  GetWebhookStatus(idOrName: string): Promise<WebhookStatusResponse>;
  ConfigureWebhook(idOrName: string, req: { secret?: string; auto_deploy: boolean; webhook_hostname?: string }): Promise<ConfigureWebhookResponse>;
  TailLogs(idOrName: string, tail: number): Promise<{ app_id: string; items: LogEntryDTO[] }>;
  StartLogStream(idOrName: string, tail: number): Promise<void>;
  StopLogStream(): Promise<void>;
  GetDesktopBuildInfo(): Promise<DesktopBuildInfo>;
  GetUpdateStatus(): Promise<UpdateStatusDTO>;
  CheckForUpdates(): Promise<UpdateStatusDTO>;
  UpdateSelfUpdateConfig(req: UpdateConfigRequest): Promise<UpdateStatusDTO>;
  ApplyUpdate(req: ApplyUpdateRequest): Promise<UpdateApplyResponse>;
  RestartDesktop(): Promise<void>;
}

declare global {
  interface Window {
    go?: {
      main?: {
        DesktopApp?: WailsDesktopApp;
      };
    };
    runtime?: {
      EventsOn(eventName: string, cb: (data: LogEntryDTO) => void): () => void;
    };
  }
}

export function getBridge(): WailsDesktopApp {
  const api = window.go?.main?.DesktopApp;
  if (!api) {
    throw new Error("Orbix Desktop Wails runtime not detected. Launch via orbix-desktop.");
  }
  return api;
}

export function subscribeLogs(cb: (entry: LogEntryDTO) => void): () => void {
  if (!window.runtime?.EventsOn) {
    return () => {};
  }
  return window.runtime.EventsOn("orbix:log", cb);
}

export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return "0 B";
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let idx = 0;
  let val = bytes;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx++;
  }
  return `${val.toFixed(idx === 0 ? 0 : 1)} ${units[idx]}`;
}

export function isAppDeployReady(app: ApplicationDTO): boolean {
  if (typeof app.deploy_ready === "boolean") {
    return app.deploy_ready;
  }
  return !(app.validation_errors && app.validation_errors.length > 0);
}

export function formatValidationErrors(app: ApplicationDTO): string {
  const errs = app.validation_errors || [];
  if (errs.length === 0) return "";
  return errs.map((e) => (e.field ? `${e.field}: ${e.message}` : e.message)).join("; ");
}

export function formatUptime(sec: number): string {
  if (!sec || sec <= 0) return "0s";
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = sec % 60;
  if (d > 0) return `${d}d ${h}h`;
  if (h > 0) return `${h}h ${m}m`;
  if (m > 0) return `${m}m ${s}s`;
  return `${s}s`;
}
