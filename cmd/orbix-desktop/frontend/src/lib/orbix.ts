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
  agent_log_access?: boolean;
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

export interface NginxSetupRequest {
  enabled: boolean;
  tls_mode: "none" | "certbot" | "wildcard" | string;
  certbot_email?: string;
  wildcard_cert_path?: string;
  wildcard_key_path?: string;
}

export interface NginxStatusDTO {
  supported: boolean;
  enabled: boolean;
  bridge_installed: boolean;
  reload_mode?: string;
  sites_dir?: string;
  tls_mode: string;
  certbot_email?: string;
  certbot_found: boolean;
  nginx_version?: string;
  managed_sites: string[];
  last_reload_at?: string;
  last_error?: string;
  bootstrap_hint?: string;
}

export interface ProxyStatusDTO {
  caddy_running: boolean;
  caddy_proxy_addr?: string;
  caddy_route_count: number;
  nginx: NginxStatusDTO;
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
  watch_paths: string[];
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
  watch_paths: string[];
}

export interface WebhookWatchPathsResponse {
  app_id: string;
  app_name: string;
  watch_paths: string[];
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

export interface AgentTokenDTO {
  id: string;
  name: string;
  scopes: string[];
  all_apps: boolean;
  apps: string[];
  status: "active" | "expired" | "revoked" | string;
  created_at: string;
  expires_at: string;
  last_used_at?: string | null;
  revoked_at?: string | null;
}

export interface AgentTokenListResponse {
  items: AgentTokenDTO[];
  total: number;
}

export interface CreateAgentTokenRequest {
  name: string;
  apps: string[];
  expires_in_days?: number;
}

export interface CreateAgentTokenResponse {
  token: AgentTokenDTO;
  plaintext: string;
}

export interface AgentSessionDTO {
  id: string;
  token_id: string;
  token_name: string;
  client_name: string;
  client_version: string;
  remote_addr: string;
  connected: boolean;
  connected_at: string;
  last_activity_at: string;
  calls_by_tool: Record<string, number>;
  apps_read: string[];
  open_follows: number;
}

export interface AgentActivityDTO {
  token_id: string;
  token_name: string;
  calls: number;
  entries: number;
  apps: string[];
  last_activity_at: string;
}

export interface AgentSessionListResponse {
  mcp_enabled: boolean;
  items: AgentSessionDTO[];
  connected_count: number;
  activity: AgentActivityDTO[];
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
  GetProxyStatus(): Promise<ProxyStatusDTO>;
  SetupNginx(req: NginxSetupRequest): Promise<NginxStatusDTO>;
  GetWebhookStatus(idOrName: string): Promise<WebhookStatusResponse>;
  ConfigureWebhook(idOrName: string, req: { secret?: string; auto_deploy: boolean; webhook_hostname?: string; watch_paths?: string[] }): Promise<ConfigureWebhookResponse>;
  SetWebhookWatchPaths(idOrName: string, req: { watch_paths: string[] }): Promise<WebhookWatchPathsResponse>;
  TailLogs(idOrName: string, tail: number): Promise<{ app_id: string; items: LogEntryDTO[] }>;
  StartLogStream(idOrName: string, tail: number): Promise<void>;
  StopLogStream(): Promise<void>;
  SetAgentLogAccess(idOrName: string, enabled: boolean): Promise<ApplicationDTO>;
  ListAgentTokens(): Promise<AgentTokenListResponse>;
  CreateAgentToken(req: CreateAgentTokenRequest): Promise<CreateAgentTokenResponse>;
  RevokeAgentToken(tokenID: string): Promise<void>;
  ListAgentSessions(): Promise<AgentSessionListResponse>;
  DisconnectAgentSession(sessionID: string): Promise<void>;
  GetDesktopBuildInfo(): Promise<DesktopBuildInfo>;
  GetUpdateStatus(): Promise<UpdateStatusDTO>;
  CheckForUpdates(): Promise<UpdateStatusDTO>;
  UpdateSelfUpdateConfig(req: UpdateConfigRequest): Promise<UpdateStatusDTO>;
  ApplyUpdate(req: ApplyUpdateRequest): Promise<UpdateApplyResponse>;
  RestartDesktop(): Promise<void>;
}

export interface WebSessionInfo {
  authenticated: boolean;
  username?: string;
  csrf_token?: string;
  expires_at?: string;
  web_mode: boolean;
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

export function isDesktopMode(): boolean {
  return Boolean(window.go?.main?.DesktopApp);
}

export function isWebMode(): boolean {
  return !isDesktopMode();
}

let webCsrfToken: string | null = null;
let webLogSource: EventSource | null = null;
const webLogListeners = new Set<(entry: LogEntryDTO) => void>();
const unauthorizedListeners = new Set<() => void>();

export function onWebUnauthorized(cb: () => void): () => void {
  unauthorizedListeners.add(cb);
  return () => {
    unauthorizedListeners.delete(cb);
  };
}

function notifyUnauthorized(): void {
  webCsrfToken = null;
  if (webLogSource) {
    webLogSource.close();
    webLogSource = null;
  }
  unauthorizedListeners.forEach((cb) => cb());
}

async function parseErrorMessage(resp: Response): Promise<string> {
  const text = await resp.text();
  if (text) {
    try {
      const parsed = JSON.parse(text) as { message?: string; error_message?: string; field?: string };
      if (parsed.message) {
        return parsed.field ? `${parsed.field}: ${parsed.message}` : parsed.message;
      }
      if (parsed.error_message) {
        return parsed.error_message;
      }
    } catch {
      return text;
    }
  }
  return `HTTP ${resp.status} ${resp.statusText}`;
}

async function webFetchJSON<T>(
  method: string,
  path: string,
  body?: unknown,
  opts?: { suppressUnauthorized?: boolean }
): Promise<T> {
  const headers: Record<string, string> = {
    Accept: "application/json",
  };
  if (body !== undefined) {
    headers["Content-Type"] = "application/json";
  }
  if (method !== "GET" && method !== "HEAD" && method !== "OPTIONS" && webCsrfToken) {
    headers["X-Orbix-CSRF"] = webCsrfToken;
  }

  const resp = await fetch(path, {
    method,
    credentials: "same-origin",
    headers,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  });

  if (resp.status === 401 && !opts?.suppressUnauthorized) {
    notifyUnauthorized();
  }

  if (!resp.ok) {
    throw new Error(await parseErrorMessage(resp));
  }

  if (resp.status === 204) {
    return undefined as T;
  }
  const text = await resp.text();
  if (!text) {
    return undefined as T;
  }
  return JSON.parse(text) as T;
}

export async function getWebSession(): Promise<WebSessionInfo> {
  const res = await webFetchJSON<WebSessionInfo>("GET", "/api/web/auth/session", undefined, {
    suppressUnauthorized: true,
  });
  webCsrfToken = res.authenticated && res.csrf_token ? res.csrf_token : null;
  return res;
}

export async function loginWeb(username: string, password: string): Promise<WebSessionInfo> {
  const res = await webFetchJSON<WebSessionInfo>(
    "POST",
    "/api/web/auth/login",
    { username, password },
    { suppressUnauthorized: true }
  );
  webCsrfToken = res.authenticated && res.csrf_token ? res.csrf_token : null;
  return res;
}

export async function logoutWeb(): Promise<void> {
  try {
    await webFetchJSON("POST", "/api/web/auth/logout", undefined, { suppressUnauthorized: true });
  } finally {
    webCsrfToken = null;
    if (webLogSource) {
      webLogSource.close();
      webLogSource = null;
    }
  }
}

const enc = (v: string) => encodeURIComponent(v);

const webBridge: WailsDesktopApp = {
  async GetConnectionInfo(): Promise<ConnectionInfo> {
    try {
      await webFetchJSON<HealthResponse>("GET", "/api/v1/system/health");
      return {
        connected: true,
        data_dir: "",
        admin_addr: window.location.host,
      };
    } catch (err) {
      return {
        connected: false,
        data_dir: "",
        admin_addr: window.location.host,
        error: err instanceof Error ? err.message : String(err),
      };
    }
  },
  async Reconnect(): Promise<ConnectionInfo> {
    return this.GetConnectionInfo();
  },
  GetHealth(): Promise<HealthResponse> {
    return webFetchJSON<HealthResponse>("GET", "/api/v1/system/health");
  },
  GetSystemInfo(): Promise<SystemInfoResponse> {
    return webFetchJSON<SystemInfoResponse>("GET", "/api/v1/system/info");
  },
  ListRuntimes(): Promise<{ items: RuntimeInfoDTO[]; total: number }> {
    return webFetchJSON("GET", "/api/v1/runtimes");
  },
  ListApps(): Promise<{ items: ApplicationDTO[]; total: number }> {
    return webFetchJSON("GET", "/api/v1/apps");
  },
  GetApp(idOrName: string): Promise<ApplicationDTO> {
    return webFetchJSON("GET", `/api/v1/apps/${enc(idOrName)}`);
  },
  async SelectDirectory(): Promise<string> {
    throw new Error("Folder picker is only available in Orbix Desktop. Enter the server path manually.");
  },
  CreateApp(req: CreateApplicationRequest): Promise<ApplicationDTO> {
    return webFetchJSON("POST", "/api/v1/apps", req);
  },
  UpdateApp(idOrName: string, req: UpdateApplicationRequest): Promise<ApplicationDTO> {
    return webFetchJSON("PATCH", `/api/v1/apps/${enc(idOrName)}`, req);
  },
  DeleteApp(idOrName: string): Promise<void> {
    return webFetchJSON("DELETE", `/api/v1/apps/${enc(idOrName)}`);
  },
  DeployApp(idOrName: string): Promise<DeploymentDTO> {
    return webFetchJSON("POST", `/api/v1/apps/${enc(idOrName)}/deploy`);
  },
  ListDeployments(idOrName: string, limit: number): Promise<{ items: DeploymentDTO[]; total: number }> {
    const q = limit > 0 ? `?limit=${limit}` : "";
    return webFetchJSON("GET", `/api/v1/apps/${enc(idOrName)}/deployments${q}`);
  },
  RollbackApp(idOrName: string, targetDeploymentID: string): Promise<DeploymentDTO> {
    return webFetchJSON("POST", `/api/v1/apps/${enc(idOrName)}/rollback`, {
      deployment_id: targetDeploymentID,
    });
  },
  CancelDeployment(deploymentID: string): Promise<DeploymentDTO> {
    return webFetchJSON("POST", `/api/v1/deployments/${enc(deploymentID)}/cancel`);
  },
  StartApp(idOrName: string): Promise<unknown> {
    return webFetchJSON("POST", `/api/v1/apps/${enc(idOrName)}/start`);
  },
  StopApp(idOrName: string): Promise<void> {
    return webFetchJSON("POST", `/api/v1/apps/${enc(idOrName)}/stop`);
  },
  RestartApp(idOrName: string): Promise<unknown> {
    return webFetchJSON("POST", `/api/v1/apps/${enc(idOrName)}/restart`);
  },
  GetAppMetrics(idOrName: string): Promise<ProcessMetricsDTO> {
    return webFetchJSON("GET", `/api/v1/apps/${enc(idOrName)}/metrics`);
  },
  ListEnv(idOrName: string): Promise<{ items: EnvVarDTO[]; total: number }> {
    return webFetchJSON("GET", `/api/v1/apps/${enc(idOrName)}/env`);
  },
  SetEnv(idOrName: string, req: { key: string; value: string; is_secret: boolean }): Promise<EnvVarDTO> {
    return webFetchJSON("PUT", `/api/v1/apps/${enc(idOrName)}/env`, req);
  },
  DeleteEnv(idOrName: string, key: string): Promise<void> {
    return webFetchJSON("DELETE", `/api/v1/apps/${enc(idOrName)}/env/${enc(key)}`);
  },
  GetAppGitTokenStatus(idOrName: string): Promise<{ configured: boolean }> {
    return webFetchJSON("GET", `/api/v1/apps/${enc(idOrName)}/git-token`);
  },
  SetAppGitToken(idOrName: string, token: string): Promise<{ configured: boolean }> {
    return webFetchJSON("PUT", `/api/v1/apps/${enc(idOrName)}/git-token`, { token });
  },
  DeleteAppGitToken(idOrName: string): Promise<void> {
    return webFetchJSON("DELETE", `/api/v1/apps/${enc(idOrName)}/git-token`);
  },
  ListDomains(appFilter: string): Promise<{ items: DomainDTO[]; total: number }> {
    const q = appFilter ? `?app=${enc(appFilter)}` : "";
    return webFetchJSON("GET", `/api/v1/domains${q}`);
  },
  AddDomain(req: { app: string; hostname: string; expose_mode?: string; local_only?: boolean }): Promise<DomainDTO> {
    return webFetchJSON("POST", "/api/v1/domains", req);
  },
  RemoveDomain(hostname: string): Promise<void> {
    return webFetchJSON("DELETE", `/api/v1/domains/${enc(hostname)}`);
  },
  GetTunnelStatus(): Promise<TunnelStatusDTO> {
    return webFetchJSON("GET", "/api/v1/tunnel/status");
  },
  SetupTunnel(req: { account_id: string; api_token: string; tunnel_name?: string; tunnel_id?: string }): Promise<TunnelStatusDTO> {
    return webFetchJSON("POST", "/api/v1/tunnel/setup", req);
  },
  GetGoDaddyStatus(): Promise<GoDaddyStatusDTO> {
    return webFetchJSON("GET", "/api/v1/dns/godaddy/status");
  },
  SetupGoDaddy(req: { api_key?: string; api_secret?: string; public_ip?: string }): Promise<GoDaddyStatusDTO> {
    return webFetchJSON("POST", "/api/v1/dns/godaddy/setup", req);
  },
  GetProxyStatus(): Promise<ProxyStatusDTO> {
    return webFetchJSON("GET", "/api/v1/proxy/status");
  },
  SetupNginx(req: NginxSetupRequest): Promise<NginxStatusDTO> {
    return webFetchJSON("POST", "/api/v1/proxy/nginx/setup", req);
  },
  GetWebhookStatus(idOrName: string): Promise<WebhookStatusResponse> {
    return webFetchJSON("GET", `/api/v1/apps/${enc(idOrName)}/webhook`);
  },
  ConfigureWebhook(idOrName: string, req: { secret?: string; auto_deploy: boolean; webhook_hostname?: string; watch_paths?: string[] }): Promise<ConfigureWebhookResponse> {
    return webFetchJSON("POST", `/api/v1/apps/${enc(idOrName)}/webhook`, req);
  },
  SetWebhookWatchPaths(idOrName: string, req: { watch_paths: string[] }): Promise<WebhookWatchPathsResponse> {
    return webFetchJSON("PUT", `/api/v1/apps/${enc(idOrName)}/webhook/paths`, req);
  },
  TailLogs(idOrName: string, tail: number): Promise<{ app_id: string; items: LogEntryDTO[] }> {
    return webFetchJSON("GET", `/api/v1/apps/${enc(idOrName)}/logs?tail=${tail}`);
  },
  async StartLogStream(idOrName: string, tail: number): Promise<void> {
    if (webLogSource) {
      webLogSource.close();
      webLogSource = null;
    }
    const url = `/api/v1/apps/${enc(idOrName)}/logs?tail=${tail}&follow=true`;
    const es = new EventSource(url, { withCredentials: true });
    const handle = (ev: MessageEvent<string>) => {
      try {
        const entry = JSON.parse(ev.data) as LogEntryDTO;
        webLogListeners.forEach((cb) => cb(entry));
      } catch {
        // ignore keepalive / non-JSON chunks
      }
    };
    // orbixd emits named SSE events ("event: log"); onmessage only receives
    // unnamed events, so the named listener is required. onmessage stays as a
    // fallback for unnamed events.
    es.addEventListener("log", handle);
    es.onmessage = handle;
    webLogSource = es;
  },
  async StopLogStream(): Promise<void> {
    if (webLogSource) {
      webLogSource.close();
      webLogSource = null;
    }
  },
  SetAgentLogAccess(idOrName: string, enabled: boolean): Promise<ApplicationDTO> {
    return webFetchJSON("PUT", `/api/v1/apps/${enc(idOrName)}/agent-log-access`, { enabled });
  },
  ListAgentTokens(): Promise<AgentTokenListResponse> {
    return webFetchJSON("GET", "/api/v1/agent-tokens");
  },
  CreateAgentToken(req: CreateAgentTokenRequest): Promise<CreateAgentTokenResponse> {
    return webFetchJSON("POST", "/api/v1/agent-tokens", req);
  },
  RevokeAgentToken(tokenID: string): Promise<void> {
    return webFetchJSON("DELETE", `/api/v1/agent-tokens/${enc(tokenID)}`);
  },
  ListAgentSessions(): Promise<AgentSessionListResponse> {
    return webFetchJSON("GET", "/api/v1/agent-sessions");
  },
  DisconnectAgentSession(sessionID: string): Promise<void> {
    return webFetchJSON("DELETE", `/api/v1/agent-sessions/${enc(sessionID)}`);
  },
  async GetDesktopBuildInfo(): Promise<DesktopBuildInfo> {
    return {
      version: "web",
      commit: "",
      build_date: "",
      os: "web",
      arch: "browser",
    };
  },
  GetUpdateStatus(): Promise<UpdateStatusDTO> {
    return webFetchJSON("GET", "/api/v1/system/update");
  },
  CheckForUpdates(): Promise<UpdateStatusDTO> {
    return webFetchJSON("POST", "/api/v1/system/update/check");
  },
  UpdateSelfUpdateConfig(req: UpdateConfigRequest): Promise<UpdateStatusDTO> {
    return webFetchJSON("PUT", "/api/v1/system/update/config", req);
  },
  ApplyUpdate(req: ApplyUpdateRequest): Promise<UpdateApplyResponse> {
    return webFetchJSON("POST", "/api/v1/system/update/apply", req);
  },
  async RestartDesktop(): Promise<void> {
    window.location.reload();
  },
};

export function getBridge(): WailsDesktopApp {
  return window.go?.main?.DesktopApp ?? webBridge;
}

export function subscribeLogs(cb: (entry: LogEntryDTO) => void): () => void {
  if (window.runtime?.EventsOn) {
    return window.runtime.EventsOn("orbix:log", cb);
  }
  webLogListeners.add(cb);
  return () => {
    webLogListeners.delete(cb);
  };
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

export function extractErrorMessage(err: unknown): string {
  if (err instanceof Error) return err.message;
  return String(err);
}

export function formatExposeMode(mode?: string): string {
  switch ((mode || "cloudflare_tunnel").toLowerCase()) {
    case "nginx_https":
      return "External Nginx (VPS :80/:443)";
    case "direct_https":
      return "Direct HTTPS";
    case "local_only":
      return "Local Caddy Only";
    case "cloudflare_tunnel":
    default:
      return "Cloudflare Tunnel";
  }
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
