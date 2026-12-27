import React, { useEffect, useRef, useState } from "react";
import {
  AlertTriangle,
  ArrowLeft,
  Bot,
  CheckCircle2,
  Globe,
  KeyRound,
  Loader2,
  Pencil,
  Play,
  RefreshCw,
  Rocket,
  RotateCcw,
  Square,
  Terminal,
  Webhook,
  XCircle,
} from "lucide-react";
import {
  ApplicationDTO,
  ConfigureWebhookResponse,
  DeploymentDTO,
  DomainDTO,
  EnvVarDTO,
  LogEntryDTO,
  ProcessMetricsDTO,
  ProxyStatusDTO,
  TunnelStatusDTO,
  WebhookStatusResponse,
  extractErrorMessage,
  formatBytes,
  formatExposeMode,
  formatUptime,
  formatValidationErrors,
  getBridge,
  isAppDeployReady,
  subscribeLogs,
} from "../lib/orbix";
import { Badge, Button, Card, Input, Label, Select, statusTone } from "../components/ui";
import { DomainExposeModeNotices, DomainExposeModeSelect } from "../components/DomainExposeMode";

const TERMINAL_DEPLOYMENT_STATUSES = ["succeeded", "failed", "cancelled", "rolled_back"];
const ACTIVE_DEPLOYMENT_POLL_MS = 3000;
const IDLE_DEPLOYMENT_POLL_MS = 10000;

function isDeploymentActive(d: DeploymentDTO): boolean {
  return !TERMINAL_DEPLOYMENT_STATUSES.includes(d.status);
}

// useDeploymentsPolling refreshes a deployment list in the background so status
// changes (queued -> building -> succeeded/failed) and webhook-triggered deploys
// show up without a manual reload. It polls faster while any deployment is active.
function useDeploymentsPolling(
  appName: string,
  items: DeploymentDTO[],
  setItems: (items: DeploymentDTO[]) => void,
  limit: number
) {
  const hasActive = items.some(isDeploymentActive);
  useEffect(() => {
    if (!appName) return;
    let cancelled = false;
    const timer = setInterval(
      async () => {
        try {
          const res = await getBridge().ListDeployments(appName, limit);
          if (!cancelled) setItems(res.items || []);
        } catch {
          // transient errors are ignored; the next tick retries
        }
      },
      hasActive ? ACTIVE_DEPLOYMENT_POLL_MS : IDLE_DEPLOYMENT_POLL_MS
    );
    return () => {
      cancelled = true;
      clearInterval(timer);
    };
  }, [appName, hasActive, limit]);
}

export function AppDetailView({
  app,
  proxyStatus,
  tunnel,
  onOpenProxySettings,
  onOpenSettings,
  onBack,
  onEditDraft,
  onRefreshApps,
  onAppUpdated,
  notify,
}: {
  app: ApplicationDTO;
  proxyStatus?: ProxyStatusDTO | null;
  tunnel?: TunnelStatusDTO | null;
  onOpenProxySettings?: () => void;
  onOpenSettings?: () => void;
  onBack: () => void;
  onEditDraft: (app: ApplicationDTO) => void;
  onRefreshApps: () => void;
  onAppUpdated?: (updated: ApplicationDTO) => void;
  notify: (msg: string, type?: "ok" | "err") => void;
}) {
  const isLocal = app.source_type === "local";
  const deployReady = isAppDeployReady(app);
  const invalidSummary = formatValidationErrors(app);
  const [tab, setTab] = useState<"overview" | "deployments" | "logs" | "env" | "domains" | "webhook">("overview");
  const [metrics, setMetrics] = useState<ProcessMetricsDTO | null>(null);
  const [deployments, setDeployments] = useState<DeploymentDTO[]>([]);
  useDeploymentsPolling(app.name, deployments, setDeployments, 25);
  const [envVars, setEnvVars] = useState<EnvVarDTO[]>([]);
  const [domains, setDomains] = useState<DomainDTO[]>([]);
  const [webhook, setWebhook] = useState<WebhookStatusResponse | null>(null);
  const [hasGitToken, setHasGitToken] = useState(false);
  const [gitTokenInput, setGitTokenInput] = useState("");
  const [newWebhookSecret, setNewWebhookSecret] = useState<ConfigureWebhookResponse | null>(null);
  const [busy, setBusy] = useState(false);

  // Sub-forms
  const [envKey, setEnvKey] = useState("");
  const [envVal, setEnvVal] = useState("");
  const [envSecret, setEnvSecret] = useState(false);
  const [hostname, setHostname] = useState("");
  const [exposeMode, setExposeMode] = useState("cloudflare_tunnel");
  const [whHost, setWhHost] = useState("");
  // One pattern per line; null = not edited yet, so polling refreshes it from the server.
  const [watchPathsDraft, setWatchPathsDraft] = useState<string | null>(null);
  const serverWatchPaths = (webhook?.watch_paths || []).join("\n");
  const watchPathsText = watchPathsDraft ?? serverWatchPaths;
  const parseWatchPaths = (text: string) =>
    text
      .split(/[\n,]/)
      .map((p) => p.trim())
      .filter(Boolean);
  useEffect(() => setWatchPathsDraft(null), [app.id]);

  const loadAll = async () => {
    try {
      const api = getBridge();
      const [m, deps, envs, doms] = await Promise.all([
        api.GetAppMetrics(app.name),
        api.ListDeployments(app.name, 25),
        api.ListEnv(app.name),
        api.ListDomains(app.name),
      ]);
      setMetrics(m);
      setDeployments(deps.items || []);
      setEnvVars(envs.items || []);
      setDomains(doms.items || []);

      if (isLocal) {
        setWebhook(null);
        setHasGitToken(false);
      } else {
        const [wh, gt] = await Promise.all([
          api.GetWebhookStatus(app.name),
          api.GetAppGitTokenStatus(app.name),
        ]);
        setWebhook(wh);
        setHasGitToken(Boolean(gt?.configured));
      }
    } catch (e) {
      notify(String(e), "err");
    }
  };

  useEffect(() => {
    if (isLocal && tab === "webhook") {
      setTab("overview");
    }
    loadAll();
  }, [app.id, isLocal]);

  const runOp = async (fn: () => Promise<void>, successMsg: string) => {
    setBusy(true);
    try {
      await fn();
      notify(successMsg);
      await loadAll();
      onRefreshApps();
    } catch (e) {
      notify(String(e), "err");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-5">
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-3">
          <Button variant="ghost" size="sm" onClick={onBack}>
            <ArrowLeft className="h-4 w-4" /> Apps
          </Button>
          <div>
            <div className="flex items-center gap-2 flex-wrap">
              <h1 className="text-xl font-semibold">{app.name}</h1>
              <Badge tone="info">{app.runtime_type}</Badge>
              {isLocal && <Badge tone="neutral">local folder</Badge>}
              {app.is_draft && <Badge tone="warn">draft</Badge>}
              {!deployReady && <Badge tone="danger">incomplete</Badge>}
              {!app.is_draft && (
                <Badge tone={statusTone(metrics?.status || app.status || "stopped")}>
                  {metrics?.status || app.status || "stopped"}
                </Badge>
              )}
              {app.agent_log_access && (
                <Badge tone="info" className="gap-1" title="Acceso de agentes a logs activado">
                  <Bot className="h-3 w-3" aria-hidden="true" />
                  Logs agentes
                </Badge>
              )}
            </div>
            <p className="text-xs font-mono text-slate-500">
              {isLocal
                ? app.local_path || "(no local path configured)"
                : `${app.repo_url || "(no repository URL)"} (${app.branch || "-"})`}
            </p>
          </div>
        </div>
        <div className="flex gap-2">
          <Button variant="secondary" disabled={busy} onClick={() => onEditDraft(app)}>
            <Pencil className="h-4 w-4" /> {app.is_draft ? "Edit Draft" : "Edit Configuration"}
          </Button>
          <Button
            disabled={busy || !deployReady}
            title={
              !deployReady
                ? `Cannot deploy until all fields are valid: ${invalidSummary}`
                : "Build and deploy application"
            }
            onClick={() =>
              runOp(async () => {
                await getBridge().DeployApp(app.name);
              }, `Deployed "${app.name}"`)
            }
          >
            <Rocket className="h-4 w-4" /> Deploy
          </Button>
          <Button
            variant="secondary"
            disabled={busy || Boolean(app.is_draft) || !app.active_deployment_id}
            onClick={() =>
              runOp(async () => {
                await getBridge().RestartApp(app.name);
              }, `Restarted "${app.name}"`)
            }
          >
            <RefreshCw className="h-4 w-4" /> Restart
          </Button>
          {metrics?.status === "running" ? (
            <Button
              variant="secondary"
              disabled={busy}
              onClick={() =>
                runOp(async () => {
                  await getBridge().StopApp(app.name);
                }, `Stopped "${app.name}"`)
              }
            >
              <Square className="h-4 w-4" /> Stop
            </Button>
          ) : (
            <Button
              variant="secondary"
              disabled={busy || Boolean(app.is_draft) || !app.active_deployment_id}
              onClick={() =>
                runOp(async () => {
                  await getBridge().StartApp(app.name);
                }, `Started "${app.name}"`)
              }
            >
              <Play className="h-4 w-4" /> Start
            </Button>
          )}
        </div>
      </div>

      {(app.is_draft || !deployReady) && (
        <div
          className={`rounded-xl border p-4 text-sm space-y-2 ${
            !deployReady
              ? "border-amber-500/40 bg-amber-500/10"
              : "border-indigo-500/40 bg-indigo-500/10"
          }`}
        >
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2 font-semibold">
              {!deployReady ? (
                <>
                  <AlertTriangle className="h-4 w-4 text-amber-500 shrink-0" />
                  <span className="text-amber-700 dark:text-amber-300">
                    {app.is_draft
                      ? "Draft application — complete all required fields before deploying"
                      : "Configuration invalid — deployment is blocked until fixed"}
                  </span>
                </>
              ) : (
                <>
                  <CheckCircle2 className="h-4 w-4 text-indigo-500 shrink-0" />
                  <span className="text-indigo-700 dark:text-indigo-300">
                    Draft configuration is valid and ready to finalize or deploy
                  </span>
                </>
              )}
            </div>
            <div className="flex gap-2">
              <Button size="sm" variant="secondary" disabled={busy} onClick={() => onEditDraft(app)}>
                <Pencil className="h-3.5 w-3.5" /> Edit Configuration
              </Button>
              {app.is_draft && deployReady && (
                <Button
                  size="sm"
                  disabled={busy}
                  onClick={() =>
                    runOp(async () => {
                      await getBridge().UpdateApp(app.name, { is_draft: false });
                    }, `Finalized "${app.name}"`)
                  }
                >
                  <CheckCircle2 className="h-3.5 w-3.5" /> Mark Ready
                </Button>
              )}
            </div>
          </div>
          {!deployReady && app.validation_errors && app.validation_errors.length > 0 && (
            <ul className="list-disc pl-5 text-xs font-mono text-slate-700 dark:text-slate-300 space-y-0.5">
              {app.validation_errors.map((ve, idx) => (
                <li key={`${ve.field}-${idx}`}>
                  <strong>{ve.field}</strong>: {ve.message}
                </li>
              ))}
            </ul>
          )}
        </div>
      )}

      {/* Tabs */}
      <div className="flex gap-1 border-b pb-2 overflow-x-auto">
        {(
          [
            ["overview", "Overview"],
            ["deployments", `Deployments (${deployments.length})`],
            ["logs", "Live Logs"],
            ["env", `Env & Secrets (${envVars.length})`],
            ["domains", `Domains (${domains.length})`],
            ...(!isLocal ? ([["webhook", "CI/CD Webhook"]] as const) : []),
          ] as const
        ).map(([id, label]) => (
          <button
            key={id}
            onClick={() => setTab(id)}
            className={`px-3 py-1.5 rounded-lg text-sm font-medium transition-colors ${
              tab === id
                ? "bg-indigo-600 text-white"
                : "text-slate-600 dark:text-slate-400 hover:bg-slate-100 dark:hover:bg-slate-800"
            }`}
          >
            {label}
          </button>
        ))}
      </div>

      {tab === "overview" && (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          <Card className="p-5 space-y-2 text-sm">
            <h2 className="font-semibold mb-2">Live Process Metrics</h2>
            <div className="grid grid-cols-2 gap-3 text-xs">
              <div>
                <span className="text-slate-500">Status</span>
                <div className="font-semibold mt-0.5">{metrics?.status || "stopped"}</div>
              </div>
              <div>
                <span className="text-slate-500">PID / Port</span>
                <div className="font-mono mt-0.5">
                  {metrics?.pid || "-"} / {metrics?.port || "-"}
                </div>
              </div>
              <div>
                <span className="text-slate-500">CPU / RAM</span>
                <div className="font-mono mt-0.5">
                  {(metrics?.cpu_percent || 0).toFixed(2)}% / {formatBytes(metrics?.memory_bytes || 0)}
                </div>
              </div>
              <div>
                <span className="text-slate-500">Uptime / Restarts</span>
                <div className="font-mono mt-0.5">
                  {formatUptime(metrics?.uptime_sec || 0)} / {metrics?.restart_count || 0}
                </div>
              </div>
            </div>
          </Card>

          <Card className="p-5 space-y-2 text-xs font-mono">
            <h2 className="font-sans text-sm font-semibold mb-2">Configuration</h2>
            <div>Source: {isLocal ? "local folder" : "git"}</div>
            {isLocal && <div className="truncate">Local Path: {app.local_path}</div>}
            <div>Strategy: {app.deploy_strategy}</div>
            <div>Restart Policy: {app.restart_policy}</div>
            <div>Health Check: {app.health_check.path} (retries={app.health_check.retries})</div>
            <div>Working Dir: {app.working_dir}</div>
            {!isLocal && <div>Auto Deploy: {String(app.auto_deploy)}</div>}
            <div>Keep Releases: {app.keep_releases}</div>
          </Card>

          {!isLocal && (
            <Card className="p-5 md:col-span-2 space-y-3">
              <div className="flex items-center justify-between">
                <h2 className="text-sm font-semibold">Private Repository Credentials (Azure Repos / GitHub / GitLab)</h2>
                <Badge tone={hasGitToken ? "success" : "neutral"}>
                  {hasGitToken ? "Encrypted PAT Configured" : "Public / No PAT"}
                </Badge>
              </div>
              <div className="flex gap-2 items-end">
                <div className="flex-1">
                  <Label>Personal Access Token (never stored in Git URLs or logs)</Label>
                  <Input
                    type="password"
                    value={gitTokenInput}
                    onChange={(e) => setGitTokenInput(e.target.value)}
                    placeholder="Paste Azure DevOps PAT (Code:Read) or GitHub PAT"
                  />
                </div>
                <Button
                  size="sm"
                  disabled={busy || !gitTokenInput.trim()}
                  onClick={() =>
                    runOp(async () => {
                      await getBridge().SetAppGitToken(app.name, gitTokenInput.trim());
                      setGitTokenInput("");
                    }, "Encrypted Git PAT saved")
                  }
                >
                  <KeyRound className="h-3.5 w-3.5" /> Save PAT
                </Button>
                {hasGitToken && (
                  <Button
                    size="sm"
                    variant="ghost"
                    className="text-rose-500"
                    disabled={busy}
                    onClick={() =>
                      runOp(async () => {
                        await getBridge().DeleteAppGitToken(app.name);
                      }, "Removed Git PAT")
                    }
                  >
                    Remove
                  </Button>
                )}
              </div>
            </Card>
          )}
        </div>
      )}

      {tab === "deployments" && (
        <Card className="overflow-hidden">
          <table className="w-full text-sm text-left">
            <thead className="bg-slate-50 dark:bg-slate-900/60 text-xs uppercase text-slate-500 border-b">
              <tr>
                <th className="px-4 py-2.5">Release</th>
                <th className="px-4 py-2.5">Status</th>
                <th className="px-4 py-2.5">Trigger</th>
                <th className="px-4 py-2.5">{isLocal ? "Snapshot" : "Commit"}</th>
                <th className="px-4 py-2.5">Port</th>
                <th className="px-4 py-2.5 text-right">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y">
              {deployments.map((d) => (
                <tr key={d.id}>
                  <td className="px-4 py-2.5 font-mono text-xs">
                    #{d.sequence_num} ({d.id.slice(0, 8)})
                  </td>
                  <td className="px-4 py-2.5">
                    <Badge tone={statusTone(d.status)}>{d.status}</Badge>
                    {d.error_message && (
                      <div className="text-xs text-rose-500 mt-1 max-w-xs truncate">{d.error_message}</div>
                    )}
                  </td>
                  <td className="px-4 py-2.5 text-xs">{d.trigger_type}</td>
                  <td className="px-4 py-2.5 font-mono text-xs">
                    {d.commit_sha ? d.commit_sha.slice(0, 8) : "-"}{" "}
                    <span className="font-sans text-slate-500">{d.commit_message}</span>
                  </td>
                  <td className="px-4 py-2.5 font-mono text-xs">{d.assigned_port || "-"}</td>
                  <td className="px-4 py-2.5 text-right">
                    {d.status === "succeeded" && d.id !== app.active_deployment_id && (
                      <Button
                        size="sm"
                        variant="secondary"
                        disabled={busy}
                        onClick={() =>
                          runOp(async () => {
                            await getBridge().RollbackApp(app.name, d.id);
                          }, `Rolled back "${app.name}" to release #${d.sequence_num}`)
                        }
                      >
                        <RotateCcw className="h-3.5 w-3.5" /> Rollback
                      </Button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
      )}

      {tab === "logs" && (
        <LogsView
          apps={[app]}
          lockedApp={app.name}
          notify={notify}
          onAppUpdated={onAppUpdated}
        />
      )}

      {tab === "env" && (
        <Card className="p-5 space-y-4">
          <div className="grid grid-cols-12 gap-2 items-end">
            <div className="col-span-4">
              <Label>Key</Label>
              <Input value={envKey} onChange={(e) => setEnvKey(e.target.value)} placeholder="AI_API_KEY" />
            </div>
            <div className="col-span-5">
              <Label>Value</Label>
              <Input
                type={envSecret ? "password" : "text"}
                value={envVal}
                onChange={(e) => setEnvVal(e.target.value)}
                placeholder="value"
              />
            </div>
            <div className="col-span-3 flex items-center gap-2 pb-1">
              <label className="flex items-center gap-1.5 text-xs cursor-pointer">
                <input type="checkbox" checked={envSecret} onChange={(e) => setEnvSecret(e.target.checked)} />
                Secret
              </label>
              <Button
                size="sm"
                disabled={busy || !envKey.trim()}
                onClick={() =>
                  runOp(async () => {
                    await getBridge().SetEnv(app.name, { key: envKey.trim(), value: envVal, is_secret: envSecret });
                    setEnvKey("");
                    setEnvVal("");
                  }, `Saved ${envSecret ? "encrypted secret" : "env"} "${envKey.trim()}"`)
                }
              >
                <KeyRound className="h-3.5 w-3.5" /> Save
              </Button>
            </div>
          </div>

          <div className="divide-y border rounded-lg">
            {envVars.map((ev) => (
              <div key={ev.key} className="px-3 py-2 flex items-center justify-between text-xs font-mono">
                <div className="flex items-center gap-2">
                  <span className="font-semibold">{ev.key}</span>
                  <Badge tone={ev.is_secret ? "warn" : "neutral"}>{ev.is_secret ? "secret" : "env"}</Badge>
                  <span className="text-slate-500">{ev.is_secret ? "********" : ev.value}</span>
                </div>
                <Button
                  size="sm"
                  variant="ghost"
                  className="text-rose-500"
                  onClick={() =>
                    runOp(async () => {
                      await getBridge().DeleteEnv(app.name, ev.key);
                    }, `Removed "${ev.key}"`)
                  }
                >
                  Remove
                </Button>
              </div>
            ))}
          </div>
        </Card>
      )}

      {tab === "domains" && (
        <Card className="p-5 space-y-4">
          <div className="space-y-2.5">
            <div className="flex flex-wrap gap-2 items-end">
              <div className="flex-1 min-w-[220px]">
                <Label>Hostname</Label>
                <Input value={hostname} onChange={(e) => setHostname(e.target.value)} placeholder="agent.example.com" />
              </div>
              <div className="w-72">
                <Label>Expose Mode</Label>
                <DomainExposeModeSelect
                  value={exposeMode}
                  onChange={setExposeMode}
                  proxyStatus={proxyStatus}
                />
              </div>
              <Button
                disabled={busy || !hostname.trim()}
                onClick={() =>
                  runOp(async () => {
                    await getBridge().AddDomain({ app: app.name, hostname: hostname.trim(), expose_mode: exposeMode });
                    setHostname("");
                  }, `Attached "${hostname.trim()}" (${formatExposeMode(exposeMode)})`)
                }
              >
                <Globe className="h-4 w-4" /> Attach Domain
              </Button>
            </div>
            <DomainExposeModeNotices
              value={exposeMode}
              proxyStatus={proxyStatus}
              tunnel={tunnel}
              onOpenProxySettings={onOpenProxySettings}
              onOpenSettings={onOpenSettings}
            />
          </div>
          <div className="divide-y border rounded-lg">
            {domains.map((d) => (
              <div key={d.id} className="px-3 py-2.5 flex items-center justify-between gap-2 text-sm">
                <div className="space-y-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-mono">{d.hostname}</span>
                    <Badge tone="info">{formatExposeMode(d.expose_mode)}</Badge>
                    <Badge tone={statusTone(d.tunnel_route_status)}>{d.tunnel_route_status}</Badge>
                    {d.expose_mode === "direct_https" && d.dns_provider === "manual" && (
                      <span className="text-xs font-mono text-amber-600 dark:text-amber-400">
                        A → {d.public_ip || "<public IP>"} (ports 80/443)
                      </span>
                    )}
                    {d.expose_mode === "nginx_https" && d.dns_provider === "godaddy" && d.public_ip && (
                      <span className="text-xs font-mono text-slate-500">GoDaddy A → {d.public_ip}</span>
                    )}
                  </div>
                  {d.last_error && (
                    <div className="text-xs font-mono text-rose-500">{d.last_error}</div>
                  )}
                </div>
                <Button
                  size="sm"
                  variant="ghost"
                  className="text-rose-500"
                  onClick={() =>
                    runOp(async () => {
                      await getBridge().RemoveDomain(d.hostname);
                    }, `Removed "${d.hostname}"`)
                  }
                >
                  Remove
                </Button>
              </div>
            ))}
          </div>
        </Card>
      )}

      {!isLocal && tab === "webhook" && (
        <Card className="p-5 space-y-4">
          <div className="flex items-center justify-between">
            <div>
              <h2 className="text-sm font-semibold flex items-center gap-2">
                <Webhook className="h-4 w-4 text-indigo-500" /> CI/CD Push Webhooks (GitHub & Azure DevOps)
              </h2>
              <p className="text-xs font-mono text-slate-500 mt-1">
                GitHub: {webhook?.endpoint_path || `/webhooks/github/${app.id}`}
              </p>
              <p className="text-xs font-mono text-slate-500">
                Azure Repos (git.pushed): {webhook?.azure_endpoint_path || `/webhooks/azure/${app.id}`}
              </p>
            </div>
            <Badge tone={webhook?.configured ? "success" : "neutral"}>
              {webhook?.configured ? "Configured" : "Not configured"}
            </Badge>
          </div>

          <div className="flex gap-2 items-end">
            <div className="flex-1">
              <Label>Optional Public Webhook Hostname (routed to isolated :9091)</Label>
              <Input value={whHost} onChange={(e) => setWhHost(e.target.value)} placeholder="hooks.example.com" />
            </div>
            <Button
              disabled={busy}
              onClick={() =>
                runOp(async () => {
                  const res = await getBridge().ConfigureWebhook(app.name, {
                    auto_deploy: true,
                    webhook_hostname: whHost.trim(),
                  });
                  setNewWebhookSecret(res);
                }, "Webhook secret generated & auto-deploy enabled")
              }
            >
              Configure / Rotate Secret
            </Button>
          </div>

          <div className="space-y-2">
            <Label>Watch Paths (monorepo filter, GitHub only — one per line)</Label>
            <textarea
              className="w-full min-h-[84px] rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent px-3 py-2 text-xs font-mono focus:outline-none focus:ring-2 focus:ring-indigo-500"
              value={watchPathsText}
              onChange={(e) => setWatchPathsDraft(e.target.value)}
              placeholder={"Recolecta-Server/**\npnpm-lock.yaml"}
              spellCheck={false}
            />
            <div className="flex items-center justify-between gap-2">
              <p className="text-xs text-slate-500">
                Empty = deploy on every push. Pushes with an incomplete file list (new branch, 20+ commits) always deploy.
              </p>
              <Button
                variant="secondary"
                disabled={busy || watchPathsDraft === null || watchPathsDraft === serverWatchPaths}
                onClick={() =>
                  runOp(async () => {
                    const res = await getBridge().SetWebhookWatchPaths(app.name, {
                      watch_paths: parseWatchPaths(watchPathsText),
                    });
                    setWebhook((prev) => (prev ? { ...prev, watch_paths: res.watch_paths } : prev));
                    setWatchPathsDraft(null);
                  }, "Watch paths saved")
                }
              >
                Save Paths
              </Button>
            </div>
          </div>

          {newWebhookSecret && (
            <div className="rounded-lg border border-amber-500/40 bg-amber-500/10 p-3 text-xs font-mono space-y-1">
              <div className="font-semibold text-amber-600 dark:text-amber-300">
                Save this Webhook Secret (shown once):
              </div>
              <div className="break-all select-all">{newWebhookSecret.webhook_secret}</div>
              <div className="font-sans text-slate-600 dark:text-slate-300 pt-1">
                • <strong>GitHub</strong>: paste as Webhook Secret on <code className="font-mono">{newWebhookSecret.endpoint_path}</code>.<br />
                • <strong>Azure DevOps Service Hooks</strong>: create Web Hook on <em>Code pushed</em> pointing to <code className="font-mono">{newWebhookSecret.azure_endpoint_path}</code> and paste this secret as <strong>Basic authentication password</strong> (or header <code className="font-mono">X-Orbix-Webhook-Token</code>).
              </div>
            </div>
          )}

          {webhook && webhook.recent_events.length > 0 && (
            <div className="divide-y border rounded-lg text-xs">
              {webhook.recent_events.map((ev) => (
                <div key={ev.id} className="px-3 py-2 flex items-center justify-between">
                  <div className="flex items-center gap-2">
                    <Badge tone={statusTone(ev.status)}>{ev.status}</Badge>
                    <span className="font-mono">{ev.event_type}</span>
                    {ev.branch && <span className="text-slate-500">({ev.branch})</span>}
                    <span className="text-slate-500">{ev.reason}</span>
                  </div>
                  <span className="text-slate-400 font-mono">{new Date(ev.received_at).toLocaleTimeString()}</span>
                </div>
              ))}
            </div>
          )}
        </Card>
      )}
    </div>
  );
}

export function DeploymentsView({
  apps,
  notify,
}: {
  apps: ApplicationDTO[];
  notify: (msg: string, type?: "ok" | "err") => void;
}) {
  const [selected, setSelected] = useState(apps[0]?.name || "");
  const [items, setItems] = useState<DeploymentDTO[]>([]);
  const [busy, setBusy] = useState(false);
  useDeploymentsPolling(selected, items, setItems, 30);

  const load = async (appName: string) => {
    if (!appName) return;
    try {
      const res = await getBridge().ListDeployments(appName, 30);
      setItems(res.items || []);
    } catch (e) {
      notify(String(e), "err");
    }
  };

  useEffect(() => {
    if (!selected && apps[0]) setSelected(apps[0].name);
  }, [apps]);

  useEffect(() => {
    if (selected) load(selected);
  }, [selected]);

  const selectedApp = apps.find((a) => a.name === selected) || null;
  const selectedDeployReady = selectedApp ? isAppDeployReady(selectedApp) : false;

  return (
    <div className="space-y-5">
      <div className="flex items-center justify-between">
        <h1 className="text-2xl font-semibold tracking-tight">Deployments</h1>
        <div className="flex gap-2 items-center">
          <Select value={selected} onChange={(e) => setSelected(e.target.value)} className="w-56">
            {apps.map((a) => (
              <option key={a.id} value={a.name}>
                {a.name}
                {a.is_draft ? " (draft)" : ""}
              </option>
            ))}
          </Select>
          <Button
            disabled={busy || !selected || !selectedDeployReady}
            title={
              selectedApp && !selectedDeployReady
                ? `Cannot deploy until valid: ${formatValidationErrors(selectedApp)}`
                : "Deploy now"
            }
            onClick={async () => {
              setBusy(true);
              try {
                await getBridge().DeployApp(selected);
                notify(`Deployed "${selected}"`);
                await load(selected);
              } catch (e) {
                notify(String(e), "err");
              } finally {
                setBusy(false);
              }
            }}
          >
            <Rocket className="h-4 w-4" /> Deploy Now
          </Button>
          <Button
            variant="secondary"
            disabled={busy || !selected}
            onClick={async () => {
              setBusy(true);
              try {
                await getBridge().RollbackApp(selected, "");
                notify(`Rolled back "${selected}" to previous release`);
                await load(selected);
              } catch (e) {
                notify(String(e), "err");
              } finally {
                setBusy(false);
              }
            }}
          >
            <RotateCcw className="h-4 w-4" /> Rollback Previous
          </Button>
        </div>
      </div>

      {selectedApp && !selectedDeployReady && (
        <div className="rounded-xl border border-amber-500/40 bg-amber-500/10 p-3.5 text-xs space-y-1">
          <div className="flex items-center gap-2 font-semibold text-amber-700 dark:text-amber-300">
            <AlertTriangle className="h-4 w-4 shrink-0" />
            Deployment disabled for "{selectedApp.name}" until all fields are valid:
          </div>
          <div className="font-mono text-slate-700 dark:text-slate-300 pl-6">
            {formatValidationErrors(selectedApp)}
          </div>
        </div>
      )}

      <Card className="overflow-hidden">
        <table className="w-full text-sm text-left">
          <thead className="bg-slate-50 dark:bg-slate-900/60 text-xs uppercase text-slate-500 border-b">
            <tr>
              <th className="px-4 py-3">Seq</th>
              <th className="px-4 py-3">Status</th>
              <th className="px-4 py-3">Trigger</th>
              <th className="px-4 py-3">Commit</th>
              <th className="px-4 py-3">Port</th>
              <th className="px-4 py-3 text-right">Action</th>
            </tr>
          </thead>
          <tbody className="divide-y">
            {items.map((d) => (
              <tr key={d.id}>
                <td className="px-4 py-2.5 font-mono text-xs">#{d.sequence_num}</td>
                <td className="px-4 py-2.5">
                  <Badge tone={statusTone(d.status)}>{d.status}</Badge>
                </td>
                <td className="px-4 py-2.5 text-xs">{d.trigger_type}</td>
                <td className="px-4 py-2.5 font-mono text-xs">
                  {d.commit_sha ? d.commit_sha.slice(0, 8) : "-"} — {d.commit_message}
                </td>
                <td className="px-4 py-2.5 font-mono text-xs">{d.assigned_port || "-"}</td>
                <td className="px-4 py-2.5 text-right">
                  {isDeploymentActive(d) && (
                    <Button
                      size="sm"
                      variant="danger"
                      onClick={async () => {
                        await getBridge().CancelDeployment(d.id);
                        await load(selected);
                      }}
                    >
                      <XCircle className="h-3.5 w-3.5" /> Cancel
                    </Button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </Card>
    </div>
  );
}

export function LogsView({
  apps,
  lockedApp,
  notify,
  onAppUpdated,
}: {
  apps: ApplicationDTO[];
  lockedApp?: string;
  notify: (msg: string, type?: "ok" | "err") => void;
  onAppUpdated?: (updated: ApplicationDTO) => void;
}) {
  const [selected, setSelected] = useState(lockedApp || apps[0]?.name || "");
  const [streamFilter, setStreamFilter] = useState("all");
  const [search, setSearch] = useState("");
  const [entries, setEntries] = useState<LogEntryDTO[]>([]);
  const [streaming, setStreaming] = useState(true);
  const [accessPending, setAccessPending] = useState(false);
  const [accessError, setAccessError] = useState<string | null>(null);
  const [confirmedAccess, setConfirmedAccess] = useState<{ appId: string; enabled: boolean } | null>(null);
  const activeAppIdRef = useRef<string | null>(null);
  const endRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (lockedApp) setSelected(lockedApp);
    else if (!selected && apps[0]) setSelected(apps[0].name);
  }, [apps, lockedApp]);

  const currentApp = apps.find((a) => a.name === selected) || null;
  activeAppIdRef.current = currentApp?.id ?? null;

  useEffect(() => {
    setAccessError(null);
    setConfirmedAccess((prev) => (prev && currentApp && prev.appId === currentApp.id ? prev : null));
  }, [currentApp?.id]);

  useEffect(() => {
    if (
      currentApp &&
      confirmedAccess &&
      confirmedAccess.appId === currentApp.id &&
      Boolean(currentApp.agent_log_access) === confirmedAccess.enabled
    ) {
      setConfirmedAccess(null);
    }
  }, [currentApp?.id, currentApp?.agent_log_access, confirmedAccess]);

  const agentLogAccessEnabled =
    currentApp && confirmedAccess && confirmedAccess.appId === currentApp.id
      ? confirmedAccess.enabled
      : Boolean(currentApp?.agent_log_access);

  const handleToggleAgentLogAccess = async () => {
    if (!currentApp || accessPending) return;
    const targetAppId = currentApp.id;
    const targetAppName = currentApp.name;
    const nextEnabled = !agentLogAccessEnabled;

    setAccessPending(true);
    setAccessError(null);
    try {
      const updated = await getBridge().SetAgentLogAccess(targetAppName, nextEnabled);
      const serverConfirmed = Boolean(updated.agent_log_access);
      if (activeAppIdRef.current === targetAppId) {
        setConfirmedAccess({ appId: targetAppId, enabled: serverConfirmed });
      }
      onAppUpdated?.(updated);
      notify(
        serverConfirmed
          ? `Acceso de agentes a logs activado para "${updated.name}".`
          : `Acceso de agentes a logs desactivado para "${updated.name}".`
      );
    } catch (e) {
      const msg = extractErrorMessage(e);
      if (activeAppIdRef.current === targetAppId) {
        setAccessError(msg);
      }
      notify(msg, "err");
    } finally {
      setAccessPending(false);
    }
  };

  useEffect(() => {
    if (!selected) return;
    setEntries([]);
    const unsub = subscribeLogs((entry) => {
      setEntries((prev) => [...prev.slice(-999), entry]);
    });
    if (streaming) {
      getBridge()
        .StartLogStream(selected, 150)
        .catch((e) => notify(String(e), "err"));
    }
    return () => {
      unsub();
      getBridge().StopLogStream().catch(() => {});
    };
  }, [selected, streaming]);

  useEffect(() => {
    endRef.current?.scrollIntoView({ behavior: "smooth" });
  }, [entries.length]);

  const filtered = entries.filter(
    (e) =>
      (streamFilter === "all" || e.stream === streamFilter) &&
      (!search || e.message.toLowerCase().includes(search.toLowerCase()))
  );

  return (
    <div className="space-y-4">
      {!lockedApp && <h1 className="text-2xl font-semibold tracking-tight">Live Logs (SSE)</h1>}

      {currentApp && (
        <Card className="p-4 space-y-2.5">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex items-start gap-3">
              <button
                type="button"
                id="agent-log-access-switch"
                role="switch"
                aria-checked={agentLogAccessEnabled}
                aria-busy={accessPending}
                aria-labelledby="agent-log-access-label"
                aria-describedby="agent-log-access-warning"
                disabled={accessPending}
                onClick={handleToggleAgentLogAccess}
                className={`relative mt-0.5 inline-flex h-6 w-11 shrink-0 items-center rounded-full border transition-colors focus:outline-none focus:ring-2 focus:ring-indigo-500/50 disabled:opacity-60 disabled:cursor-not-allowed ${
                  agentLogAccessEnabled
                    ? "bg-indigo-600 border-indigo-600"
                    : "bg-slate-200 dark:bg-slate-700 border-slate-300 dark:border-slate-600"
                }`}
              >
                <span
                  className={`inline-block h-4 w-4 rounded-full bg-white shadow-sm transition-transform ${
                    agentLogAccessEnabled ? "translate-x-5" : "translate-x-1"
                  }`}
                />
              </button>
              <div className="space-y-1">
                <div className="flex items-center gap-2 flex-wrap">
                  <label
                    id="agent-log-access-label"
                    htmlFor="agent-log-access-switch"
                    className="text-sm font-medium text-slate-900 dark:text-slate-100 cursor-pointer flex items-center gap-1.5"
                  >
                    <Bot className="h-4 w-4 text-indigo-500" aria-hidden="true" />
                    Permitir que agentes lean los logs
                  </label>
                  <Badge tone={agentLogAccessEnabled ? "success" : "neutral"}>
                    {agentLogAccessEnabled ? "Activado" : "Desactivado"}
                  </Badge>
                  {accessPending && (
                    <span className="inline-flex items-center gap-1 text-xs text-indigo-600 dark:text-indigo-400">
                      <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
                      Guardando...
                    </span>
                  )}
                </div>
                <p
                  id="agent-log-access-warning"
                  className="text-xs text-amber-700 dark:text-amber-300 flex items-start gap-1.5"
                >
                  <AlertTriangle className="h-3.5 w-3.5 shrink-0 mt-0.5" aria-hidden="true" />
                  <span>
                    Aviso: los logs pueden contener datos sensibles. Solo los agentes con un token válido y este acceso activado podrán leerlos; al desactivarlo se cortan los seguimientos abiertos de inmediato.
                  </span>
                </p>
              </div>
            </div>
          </div>

          {accessError && (
            <div
              role="alert"
              className="rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-xs text-rose-600 dark:text-rose-300"
            >
              No se pudo actualizar el acceso de agentes para <strong className="font-mono">{currentApp.name}</strong>: {accessError}
            </div>
          )}
        </Card>
      )}

      <div className="flex flex-wrap gap-2 items-center">
        {!lockedApp && (
          <Select
            aria-label="Seleccionar aplicación"
            value={selected}
            onChange={(e) => setSelected(e.target.value)}
            className="w-52"
          >
            {apps.map((a) => (
              <option key={a.id} value={a.name}>
                {a.name}
              </option>
            ))}
          </Select>
        )}
        <Select
          aria-label="Filtrar stream de logs"
          value={streamFilter}
          onChange={(e) => setStreamFilter(e.target.value)}
          className="w-36"
        >
          <option value="all">All streams</option>
          <option value="stdout">stdout</option>
          <option value="stderr">stderr</option>
          <option value="deploy">deploy</option>
          <option value="system">system</option>
        </Select>
        <Input
          aria-label="Buscar en los logs"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          placeholder="Filter log lines..."
          className="w-64"
        />
        <Button size="sm" variant="secondary" onClick={() => setStreaming((s) => !s)}>
          <Terminal className="h-3.5 w-3.5" /> {streaming ? "Pause Stream" : "Resume Stream"}
        </Button>
        <Button size="sm" variant="ghost" onClick={() => setEntries([])}>
          Clear
        </Button>
      </div>

      <Card className="bg-[#090d16] text-slate-200 font-mono text-xs p-4 h-[460px] overflow-y-auto space-y-1">
        {filtered.length === 0 ? (
          <div className="text-slate-500">Waiting for log entries...</div>
        ) : (
          filtered.map((e, i) => (
            <div key={i} className="leading-relaxed break-all">
              <span className="text-slate-500 mr-2">{new Date(e.timestamp).toLocaleTimeString()}</span>
              <span
                className={`mr-2 font-semibold ${
                  e.stream === "stderr"
                    ? "text-rose-400"
                    : e.stream === "deploy"
                    ? "text-indigo-400"
                    : "text-emerald-400"
                }`}
              >
                [{e.stream}]
              </span>
              <span>{e.message}</span>
            </div>
          ))
        )}
        <div ref={endRef} />
      </Card>
    </div>
  );
}
