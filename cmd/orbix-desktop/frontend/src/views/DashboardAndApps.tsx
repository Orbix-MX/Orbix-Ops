import React, { useState } from "react";
import {
  Activity,
  ArrowRight,
  Box,
  CheckCircle2,
  Cpu,
  FolderOpen,
  GitBranch,
  Globe,
  HardDrive,
  Play,
  Plus,
  Rocket,
  Search,
  Server,
  Square,
  Trash2,
} from "lucide-react";
import {
  ApplicationDTO,
  DomainDTO,
  SystemInfoResponse,
  TunnelStatusDTO,
  formatBytes,
  formatUptime,
  getBridge,
} from "../lib/orbix";
import { Badge, Button, Card, Input, Label, ProgressBar, Select, statusTone } from "../components/ui";

export function DashboardView({
  sysInfo,
  apps,
  domains,
  tunnel,
  onSelectApp,
  onNewApp,
  onRefresh,
}: {
  sysInfo: SystemInfoResponse | null;
  apps: ApplicationDTO[];
  domains: DomainDTO[];
  tunnel: TunnelStatusDTO | null;
  onSelectApp: (app: ApplicationDTO) => void;
  onNewApp: () => void;
  onRefresh: () => void;
}) {
  const runningCount = apps.filter((a) => (a.status || "stopped") === "running").length;

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">Dashboard</h1>
          <p className="text-sm text-slate-500 dark:text-slate-400">
            Live state from <code className="font-mono text-xs">{sysInfo?.admin_addr || "orbixd"}</code>
          </p>
        </div>
        <div className="flex gap-2">
          <Button variant="secondary" onClick={onRefresh}>
            Refresh
          </Button>
          <Button onClick={onNewApp}>
            <Plus className="h-4 w-4" /> New Application
          </Button>
        </div>
      </div>

      {/* Top KPI Cards */}
      <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-4">
        <Card className="p-4">
          <div className="flex items-center justify-between text-slate-500 dark:text-slate-400 text-xs font-medium">
            <span>APPLICATIONS</span>
            <Box className="h-4 w-4 text-indigo-500" />
          </div>
          <div className="mt-2 flex items-baseline gap-2">
            <span className="text-2xl font-bold">{apps.length}</span>
            <span className="text-xs text-emerald-500">{runningCount} active</span>
          </div>
        </Card>

        <Card className="p-4">
          <div className="flex items-center justify-between text-slate-500 dark:text-slate-400 text-xs font-medium">
            <span>DOMAINS & PROXY</span>
            <Globe className="h-4 w-4 text-sky-500" />
          </div>
          <div className="mt-2 flex items-baseline gap-2">
            <span className="text-2xl font-bold">{domains.length}</span>
            <Badge tone={tunnel?.caddy_running ? "success" : "neutral"}>
              Caddy {tunnel?.caddy_running ? "running" : "idle"}
            </Badge>
          </div>
        </Card>

        <Card className="p-4">
          <div className="flex items-center justify-between text-slate-500 dark:text-slate-400 text-xs font-medium">
            <span>CLOUDFLARE TUNNEL</span>
            <Server className="h-4 w-4 text-amber-500" />
          </div>
          <div className="mt-2 flex items-center gap-2">
            <Badge tone={tunnel?.cloudflared_running ? "success" : tunnel?.configured ? "warn" : "neutral"}>
              {tunnel?.cloudflared_running
                ? `Connected (${tunnel.connections || 1})`
                : tunnel?.configured
                ? "Configured"
                : "Not configured"}
            </Badge>
          </div>
        </Card>

        <Card className="p-4">
          <div className="flex items-center justify-between text-slate-500 dark:text-slate-400 text-xs font-medium">
            <span>DAEMON UPTIME</span>
            <Activity className="h-4 w-4 text-emerald-500" />
          </div>
          <div className="mt-2 flex items-baseline gap-2">
            <span className="text-2xl font-bold">{formatUptime(sysInfo?.uptime_sec || 0)}</span>
            <span className="text-xs text-slate-500">{sysInfo?.version || ""}</span>
          </div>
        </Card>
      </div>

      {/* Host Resources */}
      {sysInfo && (
        <div className="grid grid-cols-1 lg:grid-cols-3 gap-4">
          <Card className="p-5 space-y-3">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2 text-sm font-medium">
                <Cpu className="h-4 w-4 text-indigo-500" /> Host Compute
              </div>
              <span className="text-xs font-mono text-slate-500">
                {sysInfo.os}/{sysInfo.arch}
              </span>
            </div>
            <div className="text-sm text-slate-600 dark:text-slate-300">
              {sysInfo.hostname} — <strong>{sysInfo.cpu_cores}</strong> CPU cores
            </div>
            <div className="space-y-1.5">
              <div className="flex justify-between text-xs">
                <span>Memory</span>
                <span>
                  {sysInfo.memory_used_percent.toFixed(1)}% of {formatBytes(sysInfo.memory_total_bytes)}
                </span>
              </div>
              <ProgressBar percent={sysInfo.memory_used_percent} color="bg-indigo-500" />
            </div>
            <div className="space-y-1.5">
              <div className="flex justify-between text-xs">
                <span className="flex items-center gap-1">
                  <HardDrive className="h-3.5 w-3.5" /> Disk
                </span>
                <span>
                  {sysInfo.disk_used_percent.toFixed(1)}% of {formatBytes(sysInfo.disk_total_bytes)}
                </span>
              </div>
              <ProgressBar percent={sysInfo.disk_used_percent} color="bg-sky-500" />
            </div>
          </Card>

          <Card className="p-5 lg:col-span-2">
            <div className="flex items-center justify-between mb-3">
              <h2 className="text-sm font-semibold">Recent Applications</h2>
              <span className="text-xs text-slate-500">{apps.length} total</span>
            </div>
            {apps.length === 0 ? (
              <div className="py-8 text-center text-sm text-slate-500">
                No applications registered yet. Launch the wizard to deploy your first Python or Go AI service.
              </div>
            ) : (
              <div className="divide-y divide-slate-200 dark:divide-slate-800">
                {apps.slice(0, 6).map((app) => (
                  <div
                    key={app.id}
                    onClick={() => onSelectApp(app)}
                    className="py-2.5 flex items-center justify-between hover:bg-slate-50 dark:hover:bg-slate-800/40 px-2 rounded-lg cursor-pointer transition-colors"
                  >
                    <div>
                      <div className="font-medium text-sm flex items-center gap-2">
                        {app.name}
                        <Badge tone="info">{app.runtime_type}</Badge>
                        {app.source_type === "local" && <Badge tone="neutral">local</Badge>}
                        <Badge tone={statusTone(app.status || "stopped")}>{app.status || "stopped"}</Badge>
                        {app.desired_state === "running" && (app.status || "stopped") !== "running" && (
                          <Badge tone="warn">desired: running</Badge>
                        )}
                      </div>
                      <div className="text-xs text-slate-500 font-mono truncate max-w-md">
                        {app.source_type === "local" ? app.local_path : app.repo_url}
                      </div>
                    </div>
                    <ArrowRight className="h-4 w-4 text-slate-400" />
                  </div>
                ))}
              </div>
            )}
          </Card>
        </div>
      )}

      {sysInfo?.gpus && sysInfo.gpus.length > 0 && (
        <Card className="p-5">
          <h2 className="text-sm font-semibold mb-3">Detected NVIDIA GPUs</h2>
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            {sysInfo.gpus.map((g) => (
              <div key={g.index} className="rounded-lg border p-3 space-y-2">
                <div className="flex justify-between items-center text-sm font-medium">
                  <span>
                    GPU #{g.index}: {g.name}
                  </span>
                  <Badge tone="info">{g.temperature_c}°C</Badge>
                </div>
                <div className="flex justify-between text-xs text-slate-500">
                  <span>Utilization: {g.utilization_pct}%</span>
                  <span>
                    VRAM: {g.memory_used_mb} / {g.memory_total_mb} MiB
                  </span>
                </div>
                <ProgressBar
                  percent={g.memory_total_mb > 0 ? (g.memory_used_mb / g.memory_total_mb) * 100 : 0}
                  color="bg-emerald-500"
                />
              </div>
            ))}
          </div>
        </Card>
      )}
    </div>
  );
}

export function ApplicationsView({
  apps,
  onSelectApp,
  onNewApp,
  onRefresh,
  notify,
}: {
  apps: ApplicationDTO[];
  onSelectApp: (app: ApplicationDTO) => void;
  onNewApp: () => void;
  onRefresh: () => void;
  notify: (msg: string, type?: "ok" | "err") => void;
}) {
  const [query, setQuery] = useState("");
  const [busyId, setBusyId] = useState<string | null>(null);

  const filtered = apps.filter(
    (a) =>
      a.name.toLowerCase().includes(query.toLowerCase()) ||
      (a.repo_url || "").toLowerCase().includes(query.toLowerCase()) ||
      (a.local_path || "").toLowerCase().includes(query.toLowerCase())
  );

  const runAction = async (app: ApplicationDTO, action: "deploy" | "start" | "stop" | "delete") => {
    if (action === "delete" && !window.confirm(`Delete application "${app.name}"?`)) return;
    setBusyId(app.id);
    try {
      const api = getBridge();
      if (action === "deploy") {
        const dep = await api.DeployApp(app.name);
        notify(`Deployed "${app.name}" #${dep.sequence_num} on port ${dep.assigned_port}`);
      } else if (action === "start") {
        await api.StartApp(app.name);
        notify(`Started "${app.name}"`);
      } else if (action === "stop") {
        await api.StopApp(app.name);
        notify(`Stopped "${app.name}"`);
      } else if (action === "delete") {
        await api.DeleteApp(app.name);
        notify(`Deleted "${app.name}"`);
      }
      onRefresh();
    } catch (e) {
      notify(String(e), "err");
    } finally {
      setBusyId(null);
    }
  };

  return (
    <div className="space-y-5">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">Applications</h1>
          <p className="text-sm text-slate-500 dark:text-slate-400">
            Manage native Python & Go services, AI agents, and persistent workers.
          </p>
        </div>
        <Button onClick={onNewApp}>
          <Plus className="h-4 w-4" /> New Application
        </Button>
      </div>

      <div className="relative max-w-md">
        <Search className="h-4 w-4 absolute left-3 top-2.5 text-slate-400" />
        <Input
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="Filter by name, repository, or local folder..."
          className="pl-9"
        />
      </div>

      <Card className="overflow-hidden">
        <table className="w-full text-sm text-left">
          <thead className="bg-slate-50 dark:bg-slate-900/60 text-xs uppercase text-slate-500 border-b">
            <tr>
              <th className="px-4 py-3">Name</th>
              <th className="px-4 py-3">Runtime</th>
              <th className="px-4 py-3">Branch</th>
              <th className="px-4 py-3">Strategy</th>
              <th className="px-4 py-3">Status</th>
              <th className="px-4 py-3 text-right">Actions</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-200 dark:divide-slate-800">
            {filtered.length === 0 ? (
              <tr>
                <td colSpan={6} className="px-4 py-10 text-center text-slate-500">
                  No applications found.
                </td>
              </tr>
            ) : (
              filtered.map((app) => {
                const isLocal = app.source_type === "local";
                return (
                <tr key={app.id} className="hover:bg-slate-50/70 dark:hover:bg-slate-800/30">
                  <td className="px-4 py-3">
                    <div className="flex items-center gap-2">
                      <button
                        onClick={() => onSelectApp(app)}
                        className="font-semibold text-indigo-600 dark:text-indigo-400 hover:underline text-left"
                      >
                        {app.name}
                      </button>
                      {isLocal && <Badge tone="neutral">local</Badge>}
                    </div>
                    <div className="text-xs text-slate-500 font-mono truncate max-w-xs">
                      {isLocal ? app.local_path : app.repo_url}
                    </div>
                  </td>
                  <td className="px-4 py-3">
                    <Badge tone="info">{app.runtime_type}</Badge>
                  </td>
                  <td className="px-4 py-3 font-mono text-xs">{isLocal ? "-" : app.branch}</td>
                  <td className="px-4 py-3 text-xs">{app.deploy_strategy}</td>
                  <td className="px-4 py-3">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <Badge tone={statusTone(app.status || "stopped")}>{app.status || "stopped"}</Badge>
                      {app.status === "running" && app.port ? (
                        <span className="font-mono text-[11px] text-slate-500">:{app.port}</span>
                      ) : null}
                      {app.desired_state === "running" && (app.status || "stopped") !== "running" && (
                        <Badge tone="warn">desired: running</Badge>
                      )}
                    </div>
                  </td>
                  <td className="px-4 py-3">
                    <div className="flex justify-end gap-1.5">
                      <Button
                        size="sm"
                        disabled={busyId === app.id}
                        onClick={() => runAction(app, "deploy")}
                        title={isLocal ? "Deploy snapshot from local folder" : "Deploy latest commit"}
                      >
                        <Rocket className="h-3.5 w-3.5" /> Deploy
                      </Button>
                      {(app.status || "stopped") === "running" || (app.status || "stopped") === "starting" ? (
                        <Button
                          size="sm"
                          variant="secondary"
                          disabled={busyId === app.id}
                          onClick={() => runAction(app, "stop")}
                        >
                          <Square className="h-3.5 w-3.5" />
                        </Button>
                      ) : (
                        <Button
                          size="sm"
                          variant="secondary"
                          disabled={busyId === app.id}
                          onClick={() => runAction(app, "start")}
                        >
                          <Play className="h-3.5 w-3.5" />
                        </Button>
                      )}
                      <Button
                        size="sm"
                        variant="ghost"
                        disabled={busyId === app.id}
                        onClick={() => runAction(app, "delete")}
                        className="text-rose-500 hover:text-rose-400"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </Button>
                    </div>
                  </td>
                </tr>
                );
              })
            )}
          </tbody>
        </table>
      </Card>
    </div>
  );
}

export function NewAppWizardView({
  onCreated,
  onCancel,
  notify,
}: {
  onCreated: (app: ApplicationDTO) => void;
  onCancel: () => void;
  notify: (msg: string, type?: "ok" | "err") => void;
}) {
  const [step, setStep] = useState(1);
  const [submitting, setSubmitting] = useState(false);

  // Form fields covering all wizard areas
  const [sourceType, setSourceType] = useState<"git" | "local">("git");
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [localPath, setLocalPath] = useState("");
  const [repoURL, setRepoURL] = useState("");
  const [gitToken, setGitToken] = useState("");
  const [branch, setBranch] = useState("main");
  const [workingDir, setWorkingDir] = useState(".");

  const [runtimeType, setRuntimeType] = useState("auto");
  const [runtimeVersion, setRuntimeVersion] = useState("");
  const [installCmd, setInstallCmd] = useState("");
  const [buildCmd, setBuildCmd] = useState("");
  const [startCmd, setStartCmd] = useState("");

  const [envRows, setEnvRows] = useState<Array<{ key: string; value: string; is_secret: boolean }>>([]);
  const [newKey, setNewKey] = useState("");
  const [newVal, setNewVal] = useState("");
  const [newSecret, setNewSecret] = useState(false);

  const [healthPath, setHealthPath] = useState("/health");
  const [strategy, setStrategy] = useState("blue-green");
  const [desiredPort, setDesiredPort] = useState("0");
  const [restartPolicy, setRestartPolicy] = useState("on-failure");
  const [autoDeploy, setAutoDeploy] = useState(false);

  const [domainHostname, setDomainHostname] = useState("");
  const [domainExposeMode, setDomainExposeMode] = useState("cloudflare_tunnel");
  const [deployNow, setDeployNow] = useState(true);

  const addEnvRow = () => {
    if (!newKey.trim()) return;
    setEnvRows((prev) => [...prev, { key: newKey.trim(), value: newVal, is_secret: newSecret }]);
    setNewKey("");
    setNewVal("");
    setNewSecret(false);
  };

  const isLocal = sourceType === "local";

  const handleBrowseFolder = async () => {
    try {
      const selected = await getBridge().SelectDirectory("Select Local Application Folder");
      if (selected) {
        setLocalPath(selected);
      }
    } catch (e) {
      notify(String(e), "err");
    }
  };

  const handleSubmit = async () => {
    setSubmitting(true);
    try {
      const api = getBridge();
      const created = await api.CreateApp({
        name: name.trim(),
        description: description.trim(),
        source_type: sourceType,
        local_path: isLocal ? localPath.trim() : undefined,
        repo_url: isLocal ? undefined : repoURL.trim(),
        branch: isLocal ? undefined : branch.trim() || "main",
        working_dir: workingDir.trim() || ".",
        runtime_type: runtimeType,
        runtime_version: runtimeVersion.trim(),
        install_cmd: installCmd.trim(),
        build_cmd: buildCmd.trim(),
        start_cmd: startCmd.trim(),
        deploy_strategy: strategy,
        desired_port: parseInt(desiredPort, 10) || 0,
        restart_policy: restartPolicy,
        auto_deploy: isLocal ? false : autoDeploy,
        health_check: { path: healthPath.trim() || "/health", interval_sec: 10, timeout_sec: 5, retries: 3 },
      });

      for (const row of envRows) {
        await api.SetEnv(created.name, row);
      }

      if (!isLocal && gitToken.trim()) {
        await api.SetAppGitToken(created.name, gitToken.trim());
      }

      if (deployNow) {
        await api.DeployApp(created.name);
      }

      if (domainHostname.trim()) {
        await api.AddDomain({
          app: created.name,
          hostname: domainHostname.trim(),
          expose_mode: domainExposeMode,
        });
      }

      notify(`Application "${created.name}" created${deployNow ? " and deployed" : ""}!`);
      onCreated(created);
    } catch (e) {
      notify(String(e), "err");
    } finally {
      setSubmitting(false);
    }
  };

  const steps = ["1. Source", "2. Runtime & Build", "3. Env & Secrets", "4. Health & Network", "5. Domain & Review"];

  return (
    <div className="max-w-3xl mx-auto space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">New Application Wizard</h1>
          <p className="text-sm text-slate-500">
            Configure source (Git repository or local folder), runtime, secrets, health checks, and public domain.
          </p>
        </div>
        <Button variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
      </div>

      {/* Stepper */}
      <div className="grid grid-cols-5 gap-2">
        {steps.map((label, idx) => {
          const n = idx + 1;
          const active = step === n;
          const done = step > n;
          return (
            <button
              key={label}
              onClick={() => setStep(n)}
              className={`rounded-lg border px-2 py-2 text-xs font-medium text-center transition-colors ${
                active
                  ? "border-indigo-500 bg-indigo-500/15 text-indigo-600 dark:text-indigo-300"
                  : done
                  ? "border-emerald-500/40 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400"
                  : "text-slate-500"
              }`}
            >
              {label}
            </button>
          );
        })}
      </div>

      <Card className="p-6 space-y-4">
        {step === 1 && (
          <>
            <div>
              <Label>Deployment Source *</Label>
              <div className="grid grid-cols-1 md:grid-cols-2 gap-3 mt-1">
                <button
                  type="button"
                  onClick={() => setSourceType("git")}
                  className={`rounded-lg border p-3 text-left transition-colors ${
                    !isLocal
                      ? "border-indigo-500 bg-indigo-500/10 text-indigo-700 dark:text-indigo-300"
                      : "hover:bg-slate-50 dark:hover:bg-slate-800/40"
                  }`}
                >
                  <div className="flex items-center gap-2 font-medium text-sm">
                    <GitBranch className="h-4 w-4" /> Git Repository
                  </div>
                  <div className="text-xs text-slate-500 mt-1">
                    Clone from GitHub, Azure Repos, or GitLab with optional PAT &amp; CI/CD webhooks.
                  </div>
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setSourceType("local");
                    setAutoDeploy(false);
                  }}
                  className={`rounded-lg border p-3 text-left transition-colors ${
                    isLocal
                      ? "border-indigo-500 bg-indigo-500/10 text-indigo-700 dark:text-indigo-300"
                      : "hover:bg-slate-50 dark:hover:bg-slate-800/40"
                  }`}
                >
                  <div className="flex items-center gap-2 font-medium text-sm">
                    <FolderOpen className="h-4 w-4" /> Local Folder
                  </div>
                  <div className="text-xs text-slate-500 mt-1">
                    Deploy an immutable snapshot directly from a local folder on this host (no GitHub/Azure).
                  </div>
                </button>
              </div>
            </div>

            {isLocal ? (
              <>
                <div>
                  <Label>Application Name *</Label>
                  <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="local-ai-agent" />
                </div>
                <div>
                  <Label>Local Folder Path *</Label>
                  <div className="flex gap-2">
                    <Input
                      value={localPath}
                      onChange={(e) => setLocalPath(e.target.value)}
                      placeholder="C:\Projects\my-agent  or  /srv/apps/my-agent"
                    />
                    <Button type="button" variant="secondary" onClick={handleBrowseFolder}>
                      <FolderOpen className="h-4 w-4" /> Browse...
                    </Button>
                  </div>
                </div>
              </>
            ) : (
              <>
                <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                  <div>
                    <Label>Application Name *</Label>
                    <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="python-ai-agent" />
                  </div>
                  <div>
                    <Label>Git Branch</Label>
                    <Input value={branch} onChange={(e) => setBranch(e.target.value)} placeholder="main" />
                  </div>
                </div>
                <div>
                  <Label>Git Repository HTTPS URL * (GitHub, Azure Repos, GitLab)</Label>
                  <Input
                    value={repoURL}
                    onChange={(e) => setRepoURL(e.target.value)}
                    placeholder="https://dev.azure.com/org/project/_git/repo  or  https://github.com/org/repo"
                  />
                </div>
                <div>
                  <Label>Private Repo Git PAT (optional — Azure DevOps Code:Read / GitHub PAT, encrypted at rest)</Label>
                  <Input
                    type="password"
                    value={gitToken}
                    onChange={(e) => setGitToken(e.target.value)}
                    placeholder="Leave blank for public repositories"
                  />
                </div>
              </>
            )}

            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div>
                <Label>Working Directory (relative)</Label>
                <Input value={workingDir} onChange={(e) => setWorkingDir(e.target.value)} placeholder="." />
              </div>
              <div>
                <Label>Description</Label>
                <Input value={description} onChange={(e) => setDescription(e.target.value)} placeholder="FastAPI AI Agent" />
              </div>
            </div>
          </>
        )}

        {step === 2 && (
          <>
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div>
                <Label>Runtime</Label>
                <Select value={runtimeType} onChange={(e) => setRuntimeType(e.target.value)}>
                  <option value="auto">Auto-detect (Python / Go)</option>
                  <option value="python">Python (uv)</option>
                  <option value="go">Go</option>
                </Select>
              </div>
              <div>
                <Label>Runtime Version (optional)</Label>
                <Input value={runtimeVersion} onChange={(e) => setRuntimeVersion(e.target.value)} placeholder="e.g. 3.12" />
              </div>
            </div>
            <div>
              <Label>Custom Install Command (optional)</Label>
              <Input value={installCmd} onChange={(e) => setInstallCmd(e.target.value)} placeholder="Auto: uv sync / go mod download" />
            </div>
            <div>
              <Label>Custom Build Command (optional)</Label>
              <Input value={buildCmd} onChange={(e) => setBuildCmd(e.target.value)} placeholder="Auto: go build (for Go)" />
            </div>
            <div>
              <Label>Custom Start Command (optional, supports ${"{PORT}"})</Label>
              <Input value={startCmd} onChange={(e) => setStartCmd(e.target.value)} placeholder="Auto: uvicorn main:app --host 127.0.0.1 --port ${PORT}" />
            </div>
          </>
        )}

        {step === 3 && (
          <>
            <div className="grid grid-cols-12 gap-2 items-end">
              <div className="col-span-4">
                <Label>Key</Label>
                <Input value={newKey} onChange={(e) => setNewKey(e.target.value)} placeholder="AI_API_KEY" />
              </div>
              <div className="col-span-5">
                <Label>Value</Label>
                <Input
                  type={newSecret ? "password" : "text"}
                  value={newVal}
                  onChange={(e) => setNewVal(e.target.value)}
                  placeholder="value"
                />
              </div>
              <div className="col-span-3 flex items-center gap-2 pb-1">
                <label className="flex items-center gap-1.5 text-xs cursor-pointer">
                  <input type="checkbox" checked={newSecret} onChange={(e) => setNewSecret(e.target.checked)} />
                  Secret
                </label>
                <Button size="sm" variant="secondary" onClick={addEnvRow}>
                  Add
                </Button>
              </div>
            </div>

            {envRows.length > 0 && (
              <div className="border rounded-lg divide-y">
                {envRows.map((r, i) => (
                  <div key={i} className="px-3 py-2 flex items-center justify-between text-xs font-mono">
                    <div className="flex items-center gap-2">
                      <span className="font-semibold">{r.key}</span>
                      <Badge tone={r.is_secret ? "warn" : "neutral"}>{r.is_secret ? "encrypted secret" : "env"}</Badge>
                      <span className="text-slate-500">{r.is_secret ? "********" : r.value}</span>
                    </div>
                    <button
                      onClick={() => setEnvRows((prev) => prev.filter((_, idx) => idx !== i))}
                      className="text-rose-500 hover:underline"
                    >
                      remove
                    </button>
                  </div>
                ))}
              </div>
            )}
          </>
        )}

        {step === 4 && (
          <>
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div>
                <Label>Health Check Path</Label>
                <Input value={healthPath} onChange={(e) => setHealthPath(e.target.value)} placeholder="/health" />
              </div>
              <div>
                <Label>Internal Port (0 = auto-assign)</Label>
                <Input type="number" value={desiredPort} onChange={(e) => setDesiredPort(e.target.value)} />
              </div>
              <div>
                <Label>Deployment Strategy</Label>
                <Select value={strategy} onChange={(e) => setStrategy(e.target.value)}>
                  <option value="blue-green">blue-green (zero-downtime APIs)</option>
                  <option value="recreate">recreate (GPU / exclusive VRAM workloads)</option>
                </Select>
              </div>
              <div>
                <Label>Restart Policy</Label>
                <Select value={restartPolicy} onChange={(e) => setRestartPolicy(e.target.value)}>
                  <option value="on-failure">on-failure</option>
                  <option value="always">always</option>
                  <option value="never">never</option>
                </Select>
              </div>
            </div>
            {!isLocal && (
              <label className="flex items-center gap-2 text-sm pt-2 cursor-pointer">
                <input type="checkbox" checked={autoDeploy} onChange={(e) => setAutoDeploy(e.target.checked)} />
                Enable automatic deployment via GitHub / Azure Webhook
              </label>
            )}
          </>
        )}

        {step === 5 && (
          <>
            <div className="space-y-3">
              <div>
                <Label>Custom Domain / Subdomain (optional)</Label>
                <Input
                  value={domainHostname}
                  onChange={(e) => setDomainHostname(e.target.value)}
                  placeholder="agent.example.com"
                />
              </div>
              <div>
                <Label>Domain Expose Mode</Label>
                <Select value={domainExposeMode} onChange={(e) => setDomainExposeMode(e.target.value)}>
                  <option value="cloudflare_tunnel">Cloudflare Tunnel (HTTPS, zero open ports)</option>
                  <option value="direct_https">Direct HTTPS (GoDaddy / External DNS + Caddy Let's Encrypt :80/:443)</option>
                  <option value="local_only">Local Caddy route only (HTTP)</option>
                </Select>
              </div>
              <label className="flex items-center gap-2 text-sm font-medium pt-2 cursor-pointer">
                <input type="checkbox" checked={deployNow} onChange={(e) => setDeployNow(e.target.checked)} />
                Trigger real deployment immediately after creation
              </label>
            </div>

            <div className="rounded-lg bg-slate-50 dark:bg-slate-900/60 border p-4 text-xs space-y-1.5 font-mono">
              <div>
                <strong>App:</strong> {name || "(missing)"} ({runtimeType}) · strategy={strategy}
              </div>
              <div>
                {isLocal ? (
                  <>
                    <strong>Source:</strong> Local folder ({localPath || "(missing)"})
                  </>
                ) : (
                  <>
                    <strong>Repo:</strong> {repoURL || "(missing)"} @ {branch}
                  </>
                )}
              </div>
              <div>
                <strong>Health:</strong> {healthPath} · <strong>Env/Secrets:</strong> {envRows.length}
              </div>
              <div>
                <strong>Domain:</strong> {domainHostname || "none"}
              </div>
            </div>
          </>
        )}

        <div className="flex justify-between pt-4 border-t">
          <Button variant="secondary" disabled={step === 1} onClick={() => setStep((s) => s - 1)}>
            Back
          </Button>
          {step < 5 ? (
            <Button onClick={() => setStep((s) => s + 1)}>
              Next <ArrowRight className="h-4 w-4" />
            </Button>
          ) : (
            <Button
              disabled={submitting || !name.trim() || (isLocal ? !localPath.trim() : !repoURL.trim())}
              onClick={handleSubmit}
            >
              <CheckCircle2 className="h-4 w-4" /> {submitting ? "Deploying..." : "Create Application"}
            </Button>
          )}
        </div>
      </Card>
    </div>
  );
}
