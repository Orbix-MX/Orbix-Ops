import React, { useEffect, useState } from "react";
import {
  Activity,
  AlertTriangle,
  Ban,
  Bot,
  Check,
  CheckCircle2,
  Copy,
  Cpu,
  Download,
  Globe,
  KeyRound,
  Layers,
  LogOut,
  Network,
  Plus,
  RefreshCw,
  Server,
  ShieldCheck,
  Trash2,
  XCircle,
} from "lucide-react";
import {
  AgentTokenDTO,
  ApplicationDTO,
  ConnectionInfo,
  CreateAgentTokenResponse,
  DesktopBuildInfo,
  DomainDTO,
  EnvVarDTO,
  GoDaddyStatusDTO,
  NginxSetupRequest,
  ProcessMetricsDTO,
  ProxyStatusDTO,
  RuntimeInfoDTO,
  SystemInfoResponse,
  TunnelStatusDTO,
  UpdateStatusDTO,
  WebSessionInfo,
  extractErrorMessage,
  formatBytes,
  formatExposeMode,
  formatUptime,
  getBridge,
  isWebMode,
} from "../lib/orbix";
import { Badge, Button, Card, Input, Label, ProgressBar, Select, statusTone } from "../components/ui";
import { DomainExposeModeNotices, DomainExposeModeSelect } from "../components/DomainExposeMode";

export function DomainsView({
  apps,
  domains,
  proxyStatus,
  tunnel,
  onOpenProxySettings,
  onOpenSettings,
  onRefresh,
  notify,
}: {
  apps: ApplicationDTO[];
  domains: DomainDTO[];
  proxyStatus?: ProxyStatusDTO | null;
  tunnel?: TunnelStatusDTO | null;
  onOpenProxySettings?: () => void;
  onOpenSettings?: () => void;
  onRefresh: () => void;
  notify: (msg: string, type?: "ok" | "err") => void;
}) {
  const [appName, setAppName] = useState(apps[0]?.name || "");
  const [hostname, setHostname] = useState("");
  const [exposeMode, setExposeMode] = useState("cloudflare_tunnel");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!appName && apps[0]) setAppName(apps[0].name);
  }, [apps]);

  const appNameByID = (id: string) => apps.find((a) => a.id === id)?.name || id.slice(0, 8);

  return (
    <div className="space-y-5">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">Domains & Routing</h1>
        <p className="text-sm text-slate-500">
          Publish apps via Cloudflare Tunnel (zero open ports), Direct HTTPS (GoDaddy / external DNS + Caddy Let's Encrypt :80/:443), External Nginx (VPS :80/:443), or Local Caddy only.
        </p>
      </div>

      <Card className="p-5 space-y-3">
        <div className="grid grid-cols-1 md:grid-cols-12 gap-3 items-end">
          <div className="md:col-span-3">
            <Label>Application</Label>
            <Select value={appName} onChange={(e) => setAppName(e.target.value)}>
              {apps.map((a) => (
                <option key={a.id} value={a.name}>
                  {a.name}
                </option>
              ))}
            </Select>
          </div>
          <div className="md:col-span-4">
            <Label>Hostname (FQDN)</Label>
            <Input
              value={hostname}
              onChange={(e) => setHostname(e.target.value)}
              placeholder="agent.example.com"
            />
          </div>
          <div className="md:col-span-3">
            <Label>Expose Mode</Label>
            <DomainExposeModeSelect
              value={exposeMode}
              onChange={setExposeMode}
              proxyStatus={proxyStatus}
            />
          </div>
          <div className="md:col-span-2">
            <Button
              className="w-full"
              disabled={busy || !appName || !hostname.trim()}
              onClick={async () => {
                setBusy(true);
                try {
                  const res = await getBridge().AddDomain({
                    app: appName,
                    hostname: hostname.trim(),
                    expose_mode: exposeMode,
                  });
                  setHostname("");
                  if (res.expose_mode === "direct_https" && res.dns_provider === "manual") {
                    notify(
                      `Attached "${res.hostname}" (Direct HTTPS). Point A record -> ${res.public_ip || "<public IP>"} and open ports 80/443.`
                    );
                  } else {
                    notify(`Attached "${res.hostname}" (${formatExposeMode(res.expose_mode)}) to "${appName}"`);
                  }
                  onRefresh();
                } catch (e) {
                  notify(extractErrorMessage(e), "err");
                } finally {
                  setBusy(false);
                }
              }}
            >
              <Globe className="h-4 w-4" /> Add
            </Button>
          </div>
        </div>
        <DomainExposeModeNotices
          value={exposeMode}
          proxyStatus={proxyStatus}
          tunnel={tunnel}
          onOpenProxySettings={onOpenProxySettings}
          onOpenSettings={onOpenSettings}
        />
      </Card>

      <Card className="overflow-hidden">
        <table className="w-full text-sm text-left">
          <thead className="bg-slate-50 dark:bg-slate-900/60 text-xs uppercase text-slate-500 border-b">
            <tr>
              <th className="px-4 py-3">Hostname</th>
              <th className="px-4 py-3">Application</th>
              <th className="px-4 py-3">Mode / Provider</th>
              <th className="px-4 py-3">Status</th>
              <th className="px-4 py-3">Target / DNS Info</th>
              <th className="px-4 py-3 text-right">Action</th>
            </tr>
          </thead>
          <tbody className="divide-y">
            {domains.length === 0 ? (
              <tr>
                <td colSpan={6} className="px-4 py-10 text-center text-slate-500">
                  No domains configured yet.
                </td>
              </tr>
            ) : (
              domains.map((d) => (
                <tr key={d.id}>
                  <td className="px-4 py-3 font-mono text-xs">{d.hostname}</td>
                  <td className="px-4 py-3">{appNameByID(d.app_id)}</td>
                  <td className="px-4 py-3 text-xs">
                    <div className="font-medium">{formatExposeMode(d.expose_mode)}</div>
                    <div className="text-slate-500">
                      {d.dns_provider || (d.expose_mode === "nginx_https" ? "nginx" : d.tls_verified ? "cloudflare" : "local")}
                    </div>
                  </td>
                  <td className="px-4 py-3">
                    <Badge tone={statusTone(d.tunnel_route_status)}>{d.tunnel_route_status}</Badge>
                  </td>
                  <td className="px-4 py-3 font-mono text-xs text-slate-500">
                    {d.expose_mode === "direct_https" ? (
                      d.dns_provider === "godaddy" ? (
                        <span>GoDaddy A → {d.public_ip}</span>
                      ) : (
                        <span className="text-amber-600 dark:text-amber-400">
                          Set A record → {d.public_ip || "<public IP>"} (ports 80/443)
                        </span>
                      )
                    ) : d.expose_mode === "nginx_https" ? (
                      d.dns_provider === "godaddy" && d.public_ip ? (
                        <span>GoDaddy A → {d.public_ip} (Host Nginx)</span>
                      ) : d.public_ip ? (
                        <span>Host Nginx (:80/:443) → A {d.public_ip}</span>
                      ) : (
                        <span>Host Nginx (:80/:443) → Caddy loopback</span>
                      )
                    ) : (
                      d.cloudflare_record_id || "-"
                    )}
                    {d.last_error && (
                      <div className="text-rose-500 mt-1 break-words">{d.last_error}</div>
                    )}
                  </td>
                  <td className="px-4 py-3 text-right">
                    <Button
                      size="sm"
                      variant="ghost"
                      className="text-rose-500"
                      onClick={async () => {
                        if (!window.confirm(`Remove domain "${d.hostname}"?`)) return;
                        try {
                          await getBridge().RemoveDomain(d.hostname);
                          notify(`Removed "${d.hostname}"`);
                          onRefresh();
                        } catch (e) {
                          notify(String(e), "err");
                        }
                      }}
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </Button>
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </Card>
    </div>
  );
}

export function EnvSecretsView({
  apps,
  notify,
}: {
  apps: ApplicationDTO[];
  notify: (msg: string, type?: "ok" | "err") => void;
}) {
  const [selected, setSelected] = useState(apps[0]?.name || "");
  const [items, setItems] = useState<EnvVarDTO[]>([]);
  const [key, setKey] = useState("");
  const [value, setValue] = useState("");
  const [isSecret, setIsSecret] = useState(true);

  const load = async (appName: string) => {
    if (!appName) return;
    try {
      const res = await getBridge().ListEnv(appName);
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

  return (
    <div className="space-y-5">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">Environment Variables & Secrets</h1>
          <p className="text-sm text-slate-500">
            Secrets are encrypted at rest with AES-256-GCM + Windows DPAPI and redacted in live logs.
          </p>
        </div>
        <Select value={selected} onChange={(e) => setSelected(e.target.value)} className="w-56">
          {apps.map((a) => (
            <option key={a.id} value={a.name}>
              {a.name}
            </option>
          ))}
        </Select>
      </div>

      <Card className="p-5 space-y-4">
        <div className="grid grid-cols-12 gap-2 items-end">
          <div className="col-span-4">
            <Label>Key</Label>
            <Input value={key} onChange={(e) => setKey(e.target.value)} placeholder="OPENAI_API_KEY" />
          </div>
          <div className="col-span-5">
            <Label>Value</Label>
            <Input
              type={isSecret ? "password" : "text"}
              value={value}
              onChange={(e) => setValue(e.target.value)}
              placeholder="secret value"
            />
          </div>
          <div className="col-span-3 flex items-center gap-2 pb-1">
            <label className="flex items-center gap-1.5 text-xs cursor-pointer">
              <input type="checkbox" checked={isSecret} onChange={(e) => setIsSecret(e.target.checked)} />
              Encrypt Secret
            </label>
            <Button
              size="sm"
              disabled={!selected || !key.trim()}
              onClick={async () => {
                try {
                  await getBridge().SetEnv(selected, { key: key.trim(), value, is_secret: isSecret });
                  setKey("");
                  setValue("");
                  notify(`Saved ${isSecret ? "secret" : "env"} "${key.trim()}"`);
                  await load(selected);
                } catch (e) {
                  notify(String(e), "err");
                }
              }}
            >
              <KeyRound className="h-3.5 w-3.5" /> Save
            </Button>
          </div>
        </div>

        <div className="divide-y border rounded-lg">
          {items.length === 0 ? (
            <div className="p-6 text-center text-sm text-slate-500">No variables configured for this app.</div>
          ) : (
            items.map((it) => (
              <div key={it.key} className="px-4 py-2.5 flex items-center justify-between text-xs font-mono">
                <div className="flex items-center gap-3">
                  <span className="font-semibold">{it.key}</span>
                  <Badge tone={it.is_secret ? "warn" : "neutral"}>{it.is_secret ? "encrypted" : "plain"}</Badge>
                  <span className="text-slate-500">{it.is_secret ? "********" : it.value}</span>
                </div>
                <Button
                  size="sm"
                  variant="ghost"
                  className="text-rose-500"
                  onClick={async () => {
                    await getBridge().DeleteEnv(selected, it.key);
                    notify(`Removed "${it.key}"`);
                    await load(selected);
                  }}
                >
                  <Trash2 className="h-3.5 w-3.5" />
                </Button>
              </div>
            ))
          )}
        </div>
      </Card>
    </div>
  );
}

export function RuntimesView({
  runtimes,
  onRefresh,
}: {
  runtimes: RuntimeInfoDTO[];
  onRefresh: () => void;
}) {
  return (
    <div className="space-y-5">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">Runtimes</h1>
          <p className="text-sm text-slate-500">Native execution engines available on this Orbix Deploy host.</p>
        </div>
        <Button variant="secondary" onClick={onRefresh}>
          Re-check Host
        </Button>
      </div>

      <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
        {runtimes.map((rt) => (
          <Card key={rt.type} className="p-5 flex items-start justify-between">
            <div className="space-y-1.5">
              <div className="flex items-center gap-2">
                <Layers className="h-5 w-5 text-indigo-500" />
                <span className="text-lg font-semibold capitalize">{rt.type}</span>
                <Badge tone={rt.available ? "success" : "danger"}>{rt.available ? "Available" : "Missing"}</Badge>
              </div>
              <p className="text-xs font-mono text-slate-500">{rt.detail}</p>
            </div>
            {rt.available ? (
              <CheckCircle2 className="h-5 w-5 text-emerald-500" />
            ) : (
              <XCircle className="h-5 w-5 text-rose-500" />
            )}
          </Card>
        ))}
      </div>
    </div>
  );
}

export function MonitoringView({
  sysInfo,
  apps,
  onRefreshSystem,
}: {
  sysInfo: SystemInfoResponse | null;
  apps: ApplicationDTO[];
  onRefreshSystem: () => void;
}) {
  const [appMetrics, setAppMetrics] = useState<Record<string, ProcessMetricsDTO>>({});

  useEffect(() => {
    let active = true;
    const poll = async () => {
      try {
        const api = getBridge();
        onRefreshSystem();
        const entries = await Promise.all(
          apps.map(async (a) => {
            try {
              const m = await api.GetAppMetrics(a.name);
              return [a.id, m] as const;
            } catch {
              return null;
            }
          })
        );
        if (!active) return;
        const map: Record<string, ProcessMetricsDTO> = {};
        for (const e of entries) {
          if (e) map[e[0]] = e[1];
        }
        setAppMetrics(map);
      } catch {
        // ignore transient poll errors
      }
    };
    poll();
    const timer = setInterval(poll, 3000);
    return () => {
      active = false;
      clearInterval(timer);
    };
  }, [apps.length]);

  return (
    <div className="space-y-5">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">Live Monitoring</h1>
          <p className="text-sm text-slate-500">Auto-refreshes real OS telemetry every 3 seconds.</p>
        </div>
        <Badge tone="success">
          <Activity className="h-3 w-3 mr-1" /> Live
        </Badge>
      </div>

      {sysInfo && (
        <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
          <Card className="p-4 space-y-2">
            <div className="text-xs font-medium text-slate-500 flex items-center gap-1.5">
              <Cpu className="h-4 w-4 text-indigo-500" /> HOST CPU
            </div>
            <div className="text-2xl font-bold">{sysInfo.cpu_cores} cores</div>
            <div className="text-xs text-slate-500 font-mono">
              {sysInfo.hostname} ({sysInfo.os}/{sysInfo.arch})
            </div>
          </Card>

          <Card className="p-4 space-y-2">
            <div className="text-xs font-medium text-slate-500">HOST MEMORY</div>
            <div className="text-2xl font-bold">{sysInfo.memory_used_percent.toFixed(1)}%</div>
            <ProgressBar percent={sysInfo.memory_used_percent} />
            <div className="text-xs text-slate-500">Total: {formatBytes(sysInfo.memory_total_bytes)}</div>
          </Card>

          <Card className="p-4 space-y-2">
            <div className="text-xs font-medium text-slate-500">HOST DISK</div>
            <div className="text-2xl font-bold">{sysInfo.disk_used_percent.toFixed(1)}%</div>
            <ProgressBar percent={sysInfo.disk_used_percent} color="bg-sky-500" />
            <div className="text-xs text-slate-500">Total: {formatBytes(sysInfo.disk_total_bytes)}</div>
          </Card>
        </div>
      )}

      <Card className="overflow-hidden">
        <div className="px-4 py-3 border-b text-sm font-semibold">Application Processes</div>
        <table className="w-full text-sm text-left">
          <thead className="bg-slate-50 dark:bg-slate-900/60 text-xs uppercase text-slate-500 border-b">
            <tr>
              <th className="px-4 py-2.5">Application</th>
              <th className="px-4 py-2.5">Status</th>
              <th className="px-4 py-2.5">PID</th>
              <th className="px-4 py-2.5">Port</th>
              <th className="px-4 py-2.5">CPU</th>
              <th className="px-4 py-2.5">Memory</th>
              <th className="px-4 py-2.5">Uptime</th>
              <th className="px-4 py-2.5">Restarts</th>
            </tr>
          </thead>
          <tbody className="divide-y font-mono text-xs">
            {apps.map((a) => {
              const m = appMetrics[a.id];
              return (
                <tr key={a.id}>
                  <td className="px-4 py-2.5 font-sans font-medium text-sm">{a.name}</td>
                  <td className="px-4 py-2.5">
                    <Badge tone={statusTone(m?.status || "stopped")}>{m?.status || "stopped"}</Badge>
                  </td>
                  <td className="px-4 py-2.5">{m?.pid || "-"}</td>
                  <td className="px-4 py-2.5">{m?.port || "-"}</td>
                  <td className="px-4 py-2.5">{(m?.cpu_percent || 0).toFixed(2)}%</td>
                  <td className="px-4 py-2.5">{formatBytes(m?.memory_bytes || 0)}</td>
                  <td className="px-4 py-2.5">{formatUptime(m?.uptime_sec || 0)}</td>
                  <td className="px-4 py-2.5">{m?.restart_count || 0}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </Card>
    </div>
  );
}

const EMAIL_RE = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

function validateLinuxAbsPath(path: string, label: string, required: boolean): string | null {
  const trimmed = path.trim();
  if (!trimmed) {
    return required ? `${label} is required when TLS mode is wildcard.` : null;
  }
  if (!trimmed.startsWith("/")) {
    return `${label} must be an absolute path starting with '/'.`;
  }
  if (trimmed.includes("..")) {
    return `${label} must not contain '..'.`;
  }
  return null;
}

function validateNginxSetupForm(fields: {
  enabled: boolean;
  tlsMode: string;
  certbotEmail: string;
  wildcardCertPath: string;
  wildcardKeyPath: string;
}): string[] {
  const errs: string[] = [];
  if (!["none", "certbot", "wildcard"].includes(fields.tlsMode)) {
    errs.push("TLS mode must be none, certbot, or wildcard.");
  }
  if (fields.tlsMode === "certbot") {
    const email = fields.certbotEmail.trim();
    if (!email) {
      if (fields.enabled) {
        errs.push("Certbot email is required when TLS mode is Certbot.");
      }
    } else if (!EMAIL_RE.test(email)) {
      errs.push("Enter a valid email address for Certbot (e.g. ops@example.com).");
    }
  } else if (fields.tlsMode === "wildcard") {
    const certErr = validateLinuxAbsPath(fields.wildcardCertPath, "Wildcard certificate path", fields.enabled);
    if (certErr) errs.push(certErr);
    const keyErr = validateLinuxAbsPath(fields.wildcardKeyPath, "Wildcard private key path", fields.enabled);
    if (keyErr) errs.push(keyErr);
  }
  return errs;
}

function formatTokenStatus(status: string): { label: string; tone: "success" | "warn" | "danger" | "neutral" } {
  switch (status.toLowerCase()) {
    case "active":
      return { label: "Activo", tone: "success" };
    case "expired":
      return { label: "Expirado", tone: "warn" };
    case "revoked":
      return { label: "Revocado", tone: "danger" };
    default:
      return { label: status || "Desconocido", tone: "neutral" };
  }
}

function formatTokenDate(iso?: string | null, fallback = "-"): string {
  if (!iso) return fallback;
  const parsed = new Date(iso);
  if (Number.isNaN(parsed.getTime())) return fallback;
  return parsed.toLocaleString();
}

export function AgentTokensSection({
  connected,
  apps,
  notify,
}: {
  connected: boolean;
  apps: ApplicationDTO[];
  notify: (msg: string, type?: "ok" | "err") => void;
}) {
  const [tokens, setTokens] = useState<AgentTokenDTO[]>([]);
  const [loading, setLoading] = useState(false);
  const [listError, setListError] = useState<string | null>(null);

  const [name, setName] = useState("");
  const [scopeMode, setScopeMode] = useState<"selected" | "all">("selected");
  const [selectedApps, setSelectedApps] = useState<string[]>([]);
  const [daysInput, setDaysInput] = useState("90");
  const [creating, setCreating] = useState(false);
  const [createError, setCreateError] = useState<string | null>(null);

  // Kept strictly in component state; dropped immediately when closed or unmounted.
  const [createdToken, setCreatedToken] = useState<CreateAgentTokenResponse | null>(null);
  const [copiedPlaintext, setCopiedPlaintext] = useState(false);

  const [revokeTarget, setRevokeTarget] = useState<AgentTokenDTO | null>(null);
  const [revoking, setRevoking] = useState(false);

  const loadTokens = async () => {
    if (!connected) return;
    setLoading(true);
    setListError(null);
    try {
      const res = await getBridge().ListAgentTokens();
      setTokens(res.items || []);
    } catch (e) {
      setListError(extractErrorMessage(e));
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (connected) {
      void loadTokens();
    } else {
      setTokens([]);
      setCreatedToken(null);
    }
  }, [connected]);

  useEffect(() => {
    if (!revokeTarget) return;
    const onKeyDown = (ev: KeyboardEvent) => {
      if (ev.key === "Escape" && !revoking) {
        setRevokeTarget(null);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [revokeTarget, revoking]);

  const parsedDays = Number(daysInput.trim());
  const daysValid =
    daysInput.trim() !== "" &&
    Number.isInteger(parsedDays) &&
    parsedDays >= 1 &&
    parsedDays <= 365;

  const canCreate =
    connected &&
    !creating &&
    name.trim().length > 0 &&
    daysValid &&
    (scopeMode === "all" || selectedApps.length > 0);

  const toggleAppSelection = (appName: string) => {
    setSelectedApps((prev) =>
      prev.includes(appName) ? prev.filter((item) => item !== appName) : [...prev, appName]
    );
  };

  const handleCreate = async (ev: React.FormEvent) => {
    ev.preventDefault();
    if (!canCreate) return;
    setCreating(true);
    setCreateError(null);
    setCreatedToken(null);
    setCopiedPlaintext(false);
    try {
      const res = await getBridge().CreateAgentToken({
        name: name.trim(),
        apps: scopeMode === "all" ? ["*"] : selectedApps,
        expires_in_days: parsedDays,
      });
      setCreatedToken(res);
      setName("");
      setSelectedApps([]);
      setScopeMode("selected");
      setDaysInput("90");
      notify(`Token de agente "${res.token.name}" creado.`);
      await loadTokens();
    } catch (e) {
      const msg = extractErrorMessage(e);
      setCreateError(msg);
      notify(msg, "err");
    } finally {
      setCreating(false);
    }
  };

  const handleCopyPlaintext = async () => {
    if (!createdToken?.plaintext) return;
    try {
      await navigator.clipboard.writeText(createdToken.plaintext);
      setCopiedPlaintext(true);
      notify("Token copiado al portapapeles.");
    } catch {
      notify("No se pudo copiar automáticamente; selecciona y copia el token manualmente.", "err");
    }
  };

  const handleConfirmRevoke = async () => {
    if (!revokeTarget || revoking) return;
    setRevoking(true);
    try {
      await getBridge().RevokeAgentToken(revokeTarget.id);
      notify(`Token "${revokeTarget.name}" revocado.`);
      setRevokeTarget(null);
      await loadTokens();
    } catch (e) {
      const msg = extractErrorMessage(e);
      setListError(msg);
      notify(msg, "err");
    } finally {
      setRevoking(false);
    }
  };

  return (
    <div id="agent-tokens-settings">
      <Card className="p-5 space-y-5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-sm font-semibold flex items-center gap-2">
              <Bot className="h-4 w-4 text-indigo-500" aria-hidden="true" />
              Tokens de agentes
            </h2>
            <p className="text-xs text-slate-500 mt-0.5">
              Credenciales de solo lectura (<code className="font-mono">logs:read</code>) para que agentes MCP lean logs únicamente de las apps con acceso activado.
            </p>
          </div>
          <Button
            size="sm"
            variant="secondary"
            disabled={!connected || loading}
            onClick={() => void loadTokens()}
          >
            <RefreshCw className={`h-3.5 w-3.5 ${loading ? "animate-spin" : ""}`} aria-hidden="true" />
            Actualizar
          </Button>
        </div>

        {createdToken && (
          <div
            role="status"
            aria-live="polite"
            className="rounded-xl border border-amber-500/50 bg-amber-500/10 p-4 space-y-3"
          >
            <div className="flex items-start justify-between gap-3">
              <div className="space-y-1">
                <div className="text-sm font-semibold text-amber-700 dark:text-amber-300 flex items-center gap-1.5">
                  <AlertTriangle className="h-4 w-4 shrink-0" aria-hidden="true" />
                  Guarda este token ahora — se muestra una sola vez
                </div>
                <p className="text-xs text-slate-700 dark:text-slate-300">
                  No se guarda en texto plano en <code className="font-mono">orbixd</code> ni en el navegador. Cuando cierres este aviso no podrás volver a verlo.
                </p>
              </div>
              <Button
                size="sm"
                variant="secondary"
                onClick={() => {
                  setCreatedToken(null);
                  setCopiedPlaintext(false);
                }}
              >
                Cerrar y ocultar
              </Button>
            </div>
            <div className="flex items-center gap-2 flex-wrap">
              <code className="flex-1 min-w-[240px] rounded-lg bg-slate-950 text-slate-100 px-3 py-2 font-mono text-xs break-all select-all">
                {createdToken.plaintext}
              </code>
              <Button size="sm" variant="primary" onClick={() => void handleCopyPlaintext()}>
                {copiedPlaintext ? (
                  <>
                    <Check className="h-3.5 w-3.5" aria-hidden="true" /> Copiado
                  </>
                ) : (
                  <>
                    <Copy className="h-3.5 w-3.5" aria-hidden="true" /> Copiar token
                  </>
                )}
              </Button>
            </div>
          </div>
        )}

        <form onSubmit={handleCreate} className="rounded-xl border border-slate-200 dark:border-slate-800 p-4 space-y-4">
          <div className="text-xs font-semibold uppercase tracking-wide text-slate-500">
            Crear nuevo token de agente
          </div>

          <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
            <div className="md:col-span-2">
              <Label htmlFor="agent-token-name">Nombre del token *</Label>
              <Input
                id="agent-token-name"
                value={name}
                disabled={!connected || creating}
                onChange={(e) => {
                  setName(e.target.value);
                  setCreateError(null);
                }}
                placeholder="p. ej. claude-code-local o ci-bot"
                autoComplete="off"
              />
            </div>
            <div>
              <Label htmlFor="agent-token-days">Expiración en días (1–365) *</Label>
              <Input
                id="agent-token-days"
                type="number"
                min={1}
                max={365}
                step={1}
                value={daysInput}
                disabled={!connected || creating}
                onChange={(e) => {
                  setDaysInput(e.target.value);
                  setCreateError(null);
                }}
              />
              {!daysValid && (
                <p className="mt-1 text-xs text-rose-500">Debe ser un número entero entre 1 y 365 días.</p>
              )}
            </div>
          </div>

          <fieldset className="space-y-2.5">
            <legend className="text-xs font-medium text-slate-600 dark:text-slate-400">
              Apps permitidas
            </legend>
            <div className="flex flex-wrap gap-4 text-sm">
              <label className="inline-flex items-center gap-2 cursor-pointer">
                <input
                  type="radio"
                  name="agent-token-scope"
                  checked={scopeMode === "selected"}
                  disabled={!connected || creating}
                  onChange={() => setScopeMode("selected")}
                />
                <span>Apps específicas</span>
              </label>
              <label className="inline-flex items-center gap-2 cursor-pointer">
                <input
                  type="radio"
                  name="agent-token-scope"
                  checked={scopeMode === "all"}
                  disabled={!connected || creating}
                  onChange={() => setScopeMode("all")}
                />
                <span>Todas las que tengan el acceso activado</span>
              </label>
            </div>

            {scopeMode === "selected" && (
              <div className="rounded-lg border border-slate-200 dark:border-slate-800 p-3 space-y-2">
                {apps.length === 0 ? (
                  <p className="text-xs text-slate-500">
                    No hay aplicaciones registradas todavía. Puedes elegir &quot;Todas las que tengan el acceso activado&quot;.
                  </p>
                ) : (
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 max-h-40 overflow-y-auto">
                    {apps.map((app) => {
                      const checkboxId = `agent-token-app-${app.id}`;
                      return (
                        <label
                          key={app.id}
                          htmlFor={checkboxId}
                          className="flex items-center gap-2 text-xs cursor-pointer rounded px-2 py-1 hover:bg-slate-50 dark:hover:bg-slate-800/60"
                        >
                          <input
                            id={checkboxId}
                            type="checkbox"
                            checked={selectedApps.includes(app.name)}
                            disabled={!connected || creating}
                            onChange={() => toggleAppSelection(app.name)}
                          />
                          <span className="font-mono text-slate-900 dark:text-slate-100 truncate">{app.name}</span>
                          {!app.agent_log_access && (
                            <span className="text-[11px] text-slate-400 shrink-0">(acceso off)</span>
                          )}
                        </label>
                      );
                    })}
                  </div>
                )}
              </div>
            )}
          </fieldset>

          {createError && (
            <div
              role="alert"
              className="rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-xs text-rose-600 dark:text-rose-300"
            >
              {createError}
            </div>
          )}

          <div className="flex items-center justify-between gap-3 flex-wrap">
            <span className="text-xs text-slate-500">
              Por defecto expira en 90 días (máximo 365 días; no hay tokens sin expiración).
            </span>
            <Button type="submit" disabled={!canCreate}>
              <Plus className="h-4 w-4" aria-hidden="true" />
              {creating ? "Creando..." : "Crear token"}
            </Button>
          </div>
        </form>

        {revokeTarget && (
          <div
            role="alertdialog"
            aria-labelledby="revoke-token-title"
            aria-describedby="revoke-token-desc"
            className="rounded-xl border border-rose-500/50 bg-rose-500/10 p-4 space-y-2.5"
          >
            <div className="flex items-start gap-2.5">
              <AlertTriangle className="h-4 w-4 text-rose-500 shrink-0 mt-0.5" aria-hidden="true" />
              <div className="space-y-1.5 flex-1">
                <div id="revoke-token-title" className="text-sm font-semibold text-rose-700 dark:text-rose-300">
                  ¿Revocar el token &quot;{revokeTarget.name}&quot; ({revokeTarget.id})?
                </div>
                <p id="revoke-token-desc" className="text-xs text-slate-700 dark:text-slate-300">
                  La revocación es inmediata e irreversible: corta cualquier seguimiento de logs abierto con este token e impide nuevas llamadas MCP.
                </p>
                <div className="flex items-center gap-2 pt-1">
                  <Button
                    size="sm"
                    variant="danger"
                    disabled={revoking}
                    onClick={() => void handleConfirmRevoke()}
                  >
                    {revoking ? "Revocando..." : "Confirmar revocación"}
                  </Button>
                  <Button
                    size="sm"
                    variant="secondary"
                    disabled={revoking}
                    onClick={() => setRevokeTarget(null)}
                  >
                    Cancelar
                  </Button>
                </div>
              </div>
            </div>
          </div>
        )}

        {listError && (
          <div
            role="alert"
            className="rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-xs text-rose-600 dark:text-rose-300"
          >
            No se pudo cargar la lista de tokens: {listError}
          </div>
        )}

        <div className="overflow-x-auto rounded-lg border border-slate-200 dark:border-slate-800">
          <table className="w-full text-xs text-left">
            <thead className="bg-slate-50 dark:bg-slate-900/60 uppercase text-slate-500 border-b">
              <tr>
                <th className="px-3 py-2.5">Nombre</th>
                <th className="px-3 py-2.5">ID</th>
                <th className="px-3 py-2.5">Apps</th>
                <th className="px-3 py-2.5">Estado</th>
                <th className="px-3 py-2.5">Expiración</th>
                <th className="px-3 py-2.5">Último uso</th>
                <th className="px-3 py-2.5 text-right">Acciones</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-200 dark:divide-slate-800">
              {loading && tokens.length === 0 ? (
                <tr>
                  <td colSpan={7} className="px-3 py-6 text-center text-slate-500">
                    Cargando tokens de agentes...
                  </td>
                </tr>
              ) : tokens.length === 0 ? (
                <tr>
                  <td colSpan={7} className="px-3 py-6 text-center text-slate-500">
                    No hay tokens de agentes creados todavía.
                  </td>
                </tr>
              ) : (
                tokens.map((token) => {
                  const st = formatTokenStatus(token.status);
                  const isActive = token.status.toLowerCase() === "active";
                  return (
                    <tr key={token.id} className="align-top">
                      <td className="px-3 py-2.5 font-medium text-slate-900 dark:text-slate-100 break-words">
                        {token.name}
                      </td>
                      <td className="px-3 py-2.5 font-mono text-slate-600 dark:text-slate-300 whitespace-nowrap">
                        {token.id}
                      </td>
                      <td className="px-3 py-2.5">
                        {token.all_apps ? (
                          <span className="text-slate-700 dark:text-slate-300">
                            todas las que tengan el acceso activado
                          </span>
                        ) : token.apps && token.apps.length > 0 ? (
                          <div className="flex flex-wrap gap-1">
                            {token.apps.map((appName) => (
                              <Badge key={appName} tone="neutral" className="font-mono text-[11px]">
                                {appName}
                              </Badge>
                            ))}
                          </div>
                        ) : (
                          <span className="text-slate-400">-</span>
                        )}
                      </td>
                      <td className="px-3 py-2.5 whitespace-nowrap">
                        <Badge tone={st.tone}>{st.label}</Badge>
                      </td>
                      <td className="px-3 py-2.5 text-slate-600 dark:text-slate-300 whitespace-nowrap">
                        {formatTokenDate(token.expires_at)}
                      </td>
                      <td className="px-3 py-2.5 text-slate-600 dark:text-slate-300 whitespace-nowrap">
                        {formatTokenDate(token.last_used_at, "Nunca")}
                      </td>
                      <td className="px-3 py-2.5 text-right whitespace-nowrap">
                        {isActive ? (
                          <Button
                            size="sm"
                            variant="ghost"
                            className="text-rose-500 hover:text-rose-400"
                            disabled={revoking}
                            onClick={() => setRevokeTarget(token)}
                          >
                            <Ban className="h-3.5 w-3.5" aria-hidden="true" /> Revocar
                          </Button>
                        ) : (
                          <span className="text-slate-400">-</span>
                        )}
                      </td>
                    </tr>
                  );
                })
              )}
            </tbody>
          </table>
        </div>
      </Card>
    </div>
  );
}

export function SettingsView({
  conn,
  apps = [],
  tunnel,
  godaddy,
  proxyStatus,
  onProxyStatusChange,
  updateStatus,
  desktopBuild,
  webSession,
  onWebLogout,
  onReconnect,
  onRefresh,
  notify,
}: {
  conn: ConnectionInfo | null;
  apps?: ApplicationDTO[];
  tunnel: TunnelStatusDTO | null;
  godaddy: GoDaddyStatusDTO | null;
  proxyStatus?: ProxyStatusDTO | null;
  onProxyStatusChange?: (st: ProxyStatusDTO) => void;
  updateStatus: UpdateStatusDTO | null;
  desktopBuild: DesktopBuildInfo | null;
  webSession?: WebSessionInfo | null;
  onWebLogout?: () => void;
  onReconnect: (dataDir: string, adminAddr: string) => void;
  onRefresh: () => void;
  notify: (msg: string, type?: "ok" | "err") => void;
}) {
  const webMode = isWebMode();
  const [dataDir, setDataDir] = useState(conn?.data_dir || "");
  const [adminAddr, setAdminAddr] = useState(conn?.admin_addr || "127.0.0.1:9090");

  const [cfAccountID, setCfAccountID] = useState(tunnel?.account_id || "");
  const [cfToken, setCfToken] = useState("");
  const [cfName, setCfName] = useState(tunnel?.tunnel_name || "orbix-deploy");
  const [cfTunnelID, setCfTunnelID] = useState(tunnel?.tunnel_id || "");

  const [gdKey, setGdKey] = useState("");
  const [gdSecret, setGdSecret] = useState("");
  const [gdPublicIP, setGdPublicIP] = useState(godaddy?.public_ip || godaddy?.detected_ip || "");

  const [nginxEnabled, setNginxEnabled] = useState(Boolean(proxyStatus?.nginx?.enabled));
  const [nginxTlsMode, setNginxTlsMode] = useState(proxyStatus?.nginx?.tls_mode || "none");
  const [nginxCertbotEmail, setNginxCertbotEmail] = useState(proxyStatus?.nginx?.certbot_email || "");
  const [nginxWildcardCert, setNginxWildcardCert] = useState("");
  const [nginxWildcardKey, setNginxWildcardKey] = useState("");
  const [nginxBusy, setNginxBusy] = useState<null | "check" | "save">(null);
  const [nginxError, setNginxError] = useState<string | null>(null);

  const [updRepo, setUpdRepo] = useState(updateStatus?.policy?.repo || "Orbix-MX/Orbix-Ops");
  const [updMode, setUpdMode] = useState(updateStatus?.policy?.mode || "manual");
  const [updChannel, setUpdChannel] = useState(updateStatus?.policy?.channel || "stable");
  const [updInterval, setUpdInterval] = useState(String(updateStatus?.policy?.check_interval_sec || 21600));
  const [updToken, setUpdToken] = useState("");
  const [updBusy, setUpdBusy] = useState<null | "check" | "save" | "apply">(null);
  const [desktopRestartReady, setDesktopRestartReady] = useState(false);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!gdPublicIP && (godaddy?.public_ip || godaddy?.detected_ip)) {
      setGdPublicIP(godaddy.public_ip || godaddy.detected_ip || "");
    }
  }, [godaddy]);

  useEffect(() => {
    if (proxyStatus?.nginx) {
      setNginxEnabled(Boolean(proxyStatus.nginx.enabled));
      setNginxTlsMode(proxyStatus.nginx.tls_mode || "none");
      setNginxCertbotEmail(proxyStatus.nginx.certbot_email || "");
    }
  }, [
    proxyStatus?.nginx?.enabled,
    proxyStatus?.nginx?.tls_mode,
    proxyStatus?.nginx?.certbot_email,
  ]);

  useEffect(() => {
    if (updateStatus?.policy) {
      setUpdRepo(updateStatus.policy.repo);
      setUpdMode(updateStatus.policy.mode);
      setUpdChannel(updateStatus.policy.channel);
      setUpdInterval(String(updateStatus.policy.check_interval_sec));
    }
  }, [updateStatus?.policy?.repo, updateStatus?.policy?.mode, updateStatus?.policy?.channel, updateStatus?.policy?.check_interval_sec]);

  const nginx = proxyStatus?.nginx;
  const nginxValidationErrors = validateNginxSetupForm({
    enabled: nginxEnabled,
    tlsMode: nginxTlsMode,
    certbotEmail: nginxCertbotEmail,
    wildcardCertPath: nginxWildcardCert,
    wildcardKeyPath: nginxWildcardKey,
  });

  const handleRecheckNginx = async () => {
    setNginxBusy("check");
    setNginxError(null);
    try {
      const st = await getBridge().GetProxyStatus();
      onProxyStatusChange?.(st);
      if (!st.nginx.supported) {
        notify("Host Nginx bridge is only supported on Linux.");
      } else if (st.nginx.bridge_installed) {
        notify(
          `Nginx bridge detected (${st.nginx.nginx_version || "nginx ready"}${st.nginx.certbot_found ? ", certbot found" : ""}).`
        );
      } else {
        notify("Nginx bridge is not installed yet.", "err");
      }
      onRefresh();
    } catch (e) {
      const msg = extractErrorMessage(e);
      setNginxError(msg);
      notify(msg, "err");
    } finally {
      setNginxBusy(null);
    }
  };

  const handleSaveNginx = async () => {
    setNginxError(null);
    if (nginxValidationErrors.length > 0) {
      setNginxError(nginxValidationErrors.join(" "));
      return;
    }

    const isDisabling = !nginxEnabled;
    const effectiveTlsMode =
      isDisabling &&
      ((nginxTlsMode === "wildcard" && (!nginxWildcardCert.trim() || !nginxWildcardKey.trim())) ||
        (nginxTlsMode === "certbot" && !EMAIL_RE.test(nginxCertbotEmail.trim())))
        ? "none"
        : nginxTlsMode;

    const req: NginxSetupRequest = {
      enabled: nginxEnabled,
      tls_mode: effectiveTlsMode,
      ...(effectiveTlsMode === "certbot" ? { certbot_email: nginxCertbotEmail.trim() } : {}),
      ...(effectiveTlsMode === "wildcard"
        ? {
            wildcard_cert_path: nginxWildcardCert.trim(),
            wildcard_key_path: nginxWildcardKey.trim(),
          }
        : {}),
    };

    setNginxBusy("save");
    try {
      const updated = await getBridge().SetupNginx(req);
      setNginxEnabled(Boolean(updated.enabled));
      setNginxTlsMode(updated.tls_mode || "none");
      setNginxCertbotEmail(updated.certbot_email || "");
      setNginxWildcardKey("");
      if (proxyStatus) {
        onProxyStatusChange?.({ ...proxyStatus, nginx: updated });
      }
      notify(
        updated.enabled
          ? `Host Nginx bridge enabled (TLS: ${updated.tls_mode || "none"}).`
          : "Host Nginx bridge disabled."
      );
      onRefresh();
    } catch (e) {
      const msg = extractErrorMessage(e);
      setNginxError(msg);
      notify(msg, "err");
    } finally {
      setNginxBusy(null);
    }
  };

  return (
    <div className="space-y-6 max-w-3xl">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">Server Settings</h1>
        <p className="text-sm text-slate-500">
          {webMode
            ? "Manage your VPS Web Console session, self-updates, Host Nginx bridge, Cloudflare Tunnel, and GoDaddy / Direct HTTPS publishing."
            : "Configure local daemon connection, Host Nginx bridge, Cloudflare Tunnel, and GoDaddy / Direct HTTPS publishing. Closing this desktop window never stops orbixd or deployed applications."}
        </p>
      </div>

      {webMode ? (
        <Card className="p-5 space-y-4">
          <div className="flex items-center justify-between">
            <h2 className="text-sm font-semibold flex items-center gap-2">
              <Server className="h-4 w-4 text-indigo-500" /> Web Console Session
            </h2>
            <Badge tone={conn?.connected ? "success" : "danger"}>
              {conn?.connected ? "Connected" : "Disconnected"}
            </Badge>
          </div>
          <div className="rounded-lg bg-slate-50 dark:bg-slate-900/60 border p-3 text-xs font-mono space-y-1">
            <div>Host: {conn?.admin_addr || window.location.host}</div>
            <div>Signed in as: {webSession?.username || "admin"}</div>
            {webSession?.expires_at && (
              <div>Session expires: {new Date(webSession.expires_at).toLocaleString()}</div>
            )}
          </div>
          <div className="flex items-center gap-2">
            <Button variant="secondary" onClick={onRefresh}>
              <RefreshCw className="h-3.5 w-3.5" /> Refresh Status
            </Button>
            {onWebLogout && (
              <Button variant="danger" onClick={onWebLogout}>
                <LogOut className="h-3.5 w-3.5" /> Sign Out
              </Button>
            )}
          </div>
        </Card>
      ) : (
        <Card className="p-5 space-y-4">
          <div className="flex items-center justify-between">
            <h2 className="text-sm font-semibold flex items-center gap-2">
              <Server className="h-4 w-4 text-indigo-500" /> orbixd Daemon Connection
            </h2>
            <Badge tone={conn?.connected ? "success" : "danger"}>
              {conn?.connected ? "Connected" : "Disconnected"}
            </Badge>
          </div>
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            <div>
              <Label>Data Directory</Label>
              <Input value={dataDir} onChange={(e) => setDataDir(e.target.value)} placeholder="Auto platform default" />
            </div>
            <div>
              <Label>Admin API Loopback Address</Label>
              <Input value={adminAddr} onChange={(e) => setAdminAddr(e.target.value)} placeholder="127.0.0.1:9090" />
            </div>
          </div>
          {conn?.error && <div className="text-xs text-rose-500 font-mono">{conn.error}</div>}
          <Button variant="secondary" onClick={() => onReconnect(dataDir, adminAddr)}>
            Reconnect to orbixd
          </Button>
        </Card>
      )}

      <Card className="p-5 space-y-4">
        <div className="flex items-center justify-between">
          <h2 className="text-sm font-semibold flex items-center gap-2">
            <Download className="h-4 w-4 text-indigo-500" /> Self-Update &amp; GitHub Releases
          </h2>
          <Badge
            tone={
              updateStatus?.state === "error"
                ? "danger"
                : updateStatus?.update_available
                ? "info"
                : updateStatus?.restart_required
                ? "warn"
                : "success"
            }
          >
            {updateStatus?.update_available && updateStatus.latest
              ? `Update v${updateStatus.latest.version}`
              : updateStatus?.restart_required
              ? "Restart Required"
              : updateStatus?.state || "Idle"}
          </Badge>
        </div>

        <p className="text-xs text-slate-500">
          Downloads signed release archives (<code className="font-mono">.zip</code> / <code className="font-mono">.tar.gz</code>) verified against <code className="font-mono">SHA256SUMS.txt</code> from GitHub Releases for <code className="font-mono">orbixd</code>, <code className="font-mono">orbix</code>, and <code className="font-mono">orbix-desktop</code>.
        </p>

        <div className="rounded-lg bg-slate-50 dark:bg-slate-900/60 border p-3 text-xs font-mono space-y-1">
          <div>
            Daemon: v{updateStatus?.current_version || "?"} ({updateStatus?.os || "-"}/{updateStatus?.arch || "-"}){" "}
            | {webMode ? "Client: Web UI (embedded)" : `Desktop: v${desktopBuild?.version || "?"}`}
          </div>
          <div>
            Apply Mode: {updateStatus?.apply_mode || "-"} (self_apply={String(Boolean(updateStatus?.can_self_apply))})
            {updateStatus?.last_checked_at ? ` | Last Check: ${new Date(updateStatus.last_checked_at).toLocaleString()}` : ""}
          </div>
          {updateStatus?.latest && (
            <div>
              Latest: v{updateStatus.latest.version} ({updateStatus.latest.asset_name}, {formatBytes(updateStatus.latest.asset_size)})
            </div>
          )}
          {updateStatus?.last_error && (
            <div className="text-rose-500">Error: {updateStatus.last_error}</div>
          )}
        </div>

        {updateStatus?.latest?.body && updateStatus.update_available && (
          <div className="rounded-lg border p-3 text-xs max-h-36 overflow-y-auto whitespace-pre-wrap text-slate-600 dark:text-slate-300 bg-white dark:bg-slate-950/60">
            {updateStatus.latest.body}
          </div>
        )}

        {updateStatus?.manual_command && (
          <div className="rounded-lg border border-amber-500/40 bg-amber-500/10 p-3 text-xs space-y-1.5">
            <div className="font-medium text-amber-600 dark:text-amber-300">
              Install directory is protected. Run this verified upgrade command:
            </div>
            <div className="flex items-center gap-2">
              <code className="flex-1 font-mono text-[11px] bg-slate-950 text-slate-100 rounded px-2.5 py-1.5 overflow-x-auto">
                {updateStatus.manual_command}
              </code>
              <Button
                size="sm"
                variant="secondary"
                onClick={() => {
                  navigator.clipboard?.writeText(updateStatus.manual_command || "");
                  notify("Upgrade command copied to clipboard");
                }}
              >
                Copy
              </Button>
            </div>
          </div>
        )}

        <div className="flex flex-wrap gap-2">
          <Button
            variant="secondary"
            disabled={!conn?.connected || updBusy !== null}
            onClick={async () => {
              setUpdBusy("check");
              try {
                const st = await getBridge().CheckForUpdates();
                if (st.update_available && st.latest) {
                  notify(`Update v${st.latest.version} is available!`);
                } else {
                  notify(`Orbix Deploy v${st.current_version} is up to date.`);
                }
                onRefresh();
              } catch (e) {
                notify(String(e), "err");
              } finally {
                setUpdBusy(null);
              }
            }}
          >
            <RefreshCw className="h-3.5 w-3.5 mr-1.5 inline" />
            {updBusy === "check" ? "Checking..." : "Check for Updates"}
          </Button>

          {updateStatus?.update_available && updateStatus.latest && (
            <Button
              disabled={!conn?.connected || updBusy !== null}
              onClick={async () => {
                setUpdBusy("apply");
                try {
                  const res = await getBridge().ApplyUpdate({
                    target_version: updateStatus.latest?.version,
                    restart: true,
                  });
                  if (res.apply_mode === "staged_manual") {
                    notify("Release downloaded and SHA-256 verified. Run the manual upgrade command below.");
                  } else {
                    const replacedDesktop = (res.replaced_files || []).some((f) =>
                      f.toLowerCase().includes("orbix-desktop")
                    );
                    if (replacedDesktop) {
                      setDesktopRestartReady(true);
                    }
                    notify(
                      res.restart_issued
                        ? `Updated to v${res.status.staged_version}! orbixd service is restarting.`
                        : `Updated binaries to v${res.status.staged_version}. Restart orbixd/desktop to finish.`
                    );
                  }
                  onRefresh();
                } catch (e) {
                  notify(String(e), "err");
                } finally {
                  setUpdBusy(null);
                }
              }}
            >
              <Download className="h-3.5 w-3.5 mr-1.5 inline" />
              {updBusy === "apply"
                ? "Downloading & Verifying..."
                : `Download & Apply v${updateStatus.latest.version}`}
            </Button>
          )}

          {!webMode && (desktopRestartReady || updateStatus?.restart_required) && (
            <Button
              variant="secondary"
              disabled={updBusy !== null}
              onClick={async () => {
                try {
                  await getBridge().RestartDesktop();
                } catch (e) {
                  notify(String(e), "err");
                }
              }}
            >
              Restart Desktop Now
            </Button>
          )}
        </div>

        <div className="pt-3 border-t grid grid-cols-1 md:grid-cols-2 gap-4">
          <div>
            <Label>GitHub Repository (owner/repo)</Label>
            <Input
              value={updRepo}
              onChange={(e) => setUpdRepo(e.target.value)}
              placeholder="Orbix-MX/Orbix-Ops"
            />
          </div>
          <div>
            <Label>Update Mode</Label>
            <Select value={updMode} onChange={(e) => setUpdMode(e.target.value)}>
              <option value="manual">Manual with notifications (Recommended)</option>
              <option value="auto">Automatic download &amp; apply</option>
              <option value="disabled">Disabled</option>
            </Select>
          </div>
          <div>
            <Label>Release Channel</Label>
            <Select value={updChannel} onChange={(e) => setUpdChannel(e.target.value)}>
              <option value="stable">Stable releases only</option>
              <option value="prerelease">Include pre-releases</option>
            </Select>
          </div>
          <div>
            <Label>Check Interval</Label>
            <Select value={updInterval} onChange={(e) => setUpdInterval(e.target.value)}>
              <option value="3600">Every 1 hour</option>
              <option value="21600">Every 6 hours (Default)</option>
              <option value="43200">Every 12 hours</option>
              <option value="86400">Every 24 hours</option>
            </Select>
          </div>
          <div className="md:col-span-2">
            <Label>
              Optional GitHub Token {updateStatus?.token_configured ? "(configured — encrypted at rest)" : "(not required for public repo)"}
            </Label>
            <Input
              type="password"
              value={updToken}
              onChange={(e) => setUpdToken(e.target.value)}
              placeholder="Leave blank for public repo, or enter PAT to raise API rate limit / access private fork"
            />
          </div>
        </div>

        <div className="flex flex-wrap gap-2">
          <Button
            variant="secondary"
            disabled={!conn?.connected || updBusy !== null}
            onClick={async () => {
              setUpdBusy("save");
              try {
                await getBridge().UpdateSelfUpdateConfig({
                  repo: updRepo.trim(),
                  mode: updMode,
                  channel: updChannel,
                  check_interval_sec: Number(updInterval) || 21600,
                  github_token: updToken.trim() || undefined,
                });
                setUpdToken("");
                notify("Self-update policy saved.");
                onRefresh();
              } catch (e) {
                notify(String(e), "err");
              } finally {
                setUpdBusy(null);
              }
            }}
          >
            {updBusy === "save" ? "Saving..." : "Save Update Policy"}
          </Button>
          {updateStatus?.token_configured && (
            <Button
              variant="secondary"
              disabled={!conn?.connected || updBusy !== null}
              onClick={async () => {
                setUpdBusy("save");
                try {
                  await getBridge().UpdateSelfUpdateConfig({ clear_token: true });
                  notify("Stored GitHub token removed.");
                  onRefresh();
                } catch (e) {
                  notify(String(e), "err");
                } finally {
                  setUpdBusy(null);
                }
              }}
            >
              Clear Token
            </Button>
          )}
        </div>
      </Card>

      <Card className="p-5 space-y-4">
        <div className="flex items-center justify-between">
          <h2 className="text-sm font-semibold flex items-center gap-2">
            <ShieldCheck className="h-4 w-4 text-amber-500" /> Cloudflare Tunnel & Caddy Proxy
          </h2>
          <Badge tone={tunnel?.cloudflared_running ? "success" : tunnel?.configured ? "warn" : "neutral"}>
            {tunnel?.cloudflared_running ? "Tunnel Connected" : tunnel?.configured ? "Configured" : "Not Setup"}
          </Badge>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div>
            <Label>Cloudflare Account ID *</Label>
            <Input value={cfAccountID} onChange={(e) => setCfAccountID(e.target.value)} placeholder="32-char account ID" />
          </div>
          <div>
            <Label>Scoped Cloudflare API Token * (DNS Edit + Tunnel Edit)</Label>
            <Input
              type="password"
              value={cfToken}
              onChange={(e) => setCfToken(e.target.value)}
              placeholder="Never uses Global API Key"
            />
          </div>
          <div>
            <Label>Tunnel Name</Label>
            <Input value={cfName} onChange={(e) => setCfName(e.target.value)} placeholder="orbix-deploy" />
          </div>
          <div>
            <Label>Existing Tunnel ID (optional)</Label>
            <Input value={cfTunnelID} onChange={(e) => setCfTunnelID(e.target.value)} placeholder="Leave blank to create new" />
          </div>
        </div>

        <Button
          disabled={busy || !cfAccountID.trim() || !cfToken.trim()}
          onClick={async () => {
            setBusy(true);
            try {
              await getBridge().SetupTunnel({
                account_id: cfAccountID.trim(),
                api_token: cfToken.trim(),
                tunnel_name: cfName.trim(),
                tunnel_id: cfTunnelID.trim(),
              });
              setCfToken("");
              notify("Cloudflare Tunnel configured and started!");
              onRefresh();
            } catch (e) {
              notify(String(e), "err");
            } finally {
              setBusy(false);
            }
          }}
        >
          {busy ? "Configuring Tunnel..." : "Save & Start Cloudflare Tunnel"}
        </Button>

        {tunnel && (
          <div className="rounded-lg bg-slate-50 dark:bg-slate-900/60 border p-3 text-xs font-mono space-y-1">
            <div>Caddy Reverse Proxy: running={String(tunnel.caddy_running)} ({tunnel.caddy_proxy_addr || "127.0.0.1:20180"}, routes={tunnel.caddy_route_count})</div>
            <div>cloudflared: running={String(tunnel.cloudflared_running)} (pid={tunnel.cloudflared_pid || 0}, remote={tunnel.remote_status || "-"})</div>
          </div>
        )}
      </Card>

      <div id="proxy-nginx-settings">
        <Card className="p-5 space-y-4">
          <div className="flex items-center justify-between gap-2 flex-wrap">
            <h2 className="text-sm font-semibold flex items-center gap-2">
              <Network className="h-4 w-4 text-sky-500" /> Proxy › Host Nginx Bridge (VPS :80/:443)
            </h2>
            <Badge
              tone={
                !nginx
                  ? "neutral"
                  : !nginx.supported
                  ? "neutral"
                  : !nginx.bridge_installed
                  ? "warn"
                  : nginx.enabled
                  ? "success"
                  : "info"
              }
            >
              {!nginx
                ? "Status Unavailable"
                : !nginx.supported
                ? "Linux Only"
                : !nginx.bridge_installed
                ? "Bridge Not Installed"
                : nginx.enabled
                ? `Active (${nginx.tls_mode || "none"})`
                : "Disabled"}
            </Badge>
          </div>

          <p className="text-xs text-slate-500">
            Expose applications through an existing host Nginx server on ports :80/:443 while keeping embedded Caddy on loopback for zero-downtime blue-green routing and SSE streaming.
          </p>

          <div className="rounded-lg bg-slate-50 dark:bg-slate-900/60 border p-3 text-xs font-mono space-y-1">
            <div>
              Caddy Loopback: running={String(Boolean(proxyStatus?.caddy_running))} (
              {proxyStatus?.caddy_proxy_addr || tunnel?.caddy_proxy_addr || "127.0.0.1:20180"}, routes=
              {proxyStatus?.caddy_route_count ?? tunnel?.caddy_route_count ?? 0})
            </div>
            {nginx ? (
              <>
                <div>
                  Nginx Bridge: supported={String(nginx.supported)} | installed={String(nginx.bridge_installed)} | enabled={String(nginx.enabled)}
                  {nginx.reload_mode ? ` | reload_mode=${nginx.reload_mode}` : ""}
                </div>
                <div>
                  Nginx: {nginx.nginx_version || "-"} | Certbot: {nginx.certbot_found ? "detected" : "not found"} | TLS Mode: {nginx.tls_mode || "none"}
                </div>
                <div>
                  Managed Sites ({nginx.managed_sites?.length || 0}):{" "}
                  {nginx.managed_sites && nginx.managed_sites.length > 0 ? nginx.managed_sites.join(", ") : "none"}
                  {nginx.sites_dir ? ` | dir=${nginx.sites_dir}` : ""}
                </div>
                <div>
                  Last Reload: {nginx.last_reload_at ? new Date(nginx.last_reload_at).toLocaleString() : "-"}
                </div>
                {nginx.last_error && (
                  <div className="text-rose-500 break-words">Last Error: {nginx.last_error}</div>
                )}
              </>
            ) : (
              <div className="text-slate-500">Proxy status not loaded yet.</div>
            )}
          </div>

          {!nginx ? (
            <div className="flex items-center gap-2">
              <Button
                variant="secondary"
                disabled={!conn?.connected || nginxBusy !== null}
                onClick={handleRecheckNginx}
              >
                <RefreshCw className="h-3.5 w-3.5" />
                {nginxBusy === "check" ? "Checking..." : "Re-check Bridge"}
              </Button>
            </div>
          ) : !nginx.supported ? (
            <div className="rounded-lg border border-slate-300/60 dark:border-slate-700 bg-slate-100/70 dark:bg-slate-900/50 p-3 text-xs text-slate-600 dark:text-slate-300">
              Host Nginx bridge is only available on Linux hosts. Use Cloudflare Tunnel or Direct HTTPS on this platform.
            </div>
          ) : (
            <>
              {!nginx.bridge_installed && (
                <div className="rounded-lg border border-amber-500/40 bg-amber-500/10 p-3 text-xs space-y-2">
                  <div className="font-medium text-amber-700 dark:text-amber-300">
                    Nginx bridge is not installed yet. Run this one-time bootstrap script as root on the VPS:
                  </div>
                  <div className="flex items-center gap-2">
                    <code className="flex-1 font-mono text-[11px] bg-slate-950 text-slate-100 rounded px-2.5 py-1.5 overflow-x-auto">
                      {nginx.bootstrap_hint || "sudo bash setup-nginx-bridge.sh"}
                    </code>
                    <Button
                      size="sm"
                      variant="secondary"
                      onClick={() => {
                        const cmd = nginx.bootstrap_hint || "sudo bash setup-nginx-bridge.sh";
                        navigator.clipboard?.writeText(cmd);
                        notify("Bootstrap command copied to clipboard");
                      }}
                    >
                      <Copy className="h-3.5 w-3.5" /> Copy
                    </Button>
                  </div>
                  <div>
                    <Button
                      size="sm"
                      variant="secondary"
                      disabled={!conn?.connected || nginxBusy !== null}
                      onClick={handleRecheckNginx}
                    >
                      <RefreshCw className="h-3.5 w-3.5" />
                      {nginxBusy === "check" ? "Checking..." : "Re-check Bridge"}
                    </Button>
                  </div>
                </div>
              )}

              <div className="rounded-lg border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-xs text-slate-600 dark:text-slate-300 flex items-start gap-2">
                <AlertTriangle className="h-3.5 w-3.5 text-amber-500 shrink-0 mt-0.5" />
                <span>
                  Reloading Nginx applies the entire server Nginx configuration. Orbix validates with{" "}
                  <code className="font-mono">nginx -t</code> before reloading and never modifies your existing site files.
                </span>
              </div>

              <div className="space-y-4 pt-1">
                <label
                  className={`flex items-center gap-2.5 text-sm font-medium ${
                    !nginx.bridge_installed ? "opacity-50 cursor-not-allowed" : "cursor-pointer"
                  }`}
                >
                  <input
                    type="checkbox"
                    checked={nginxEnabled}
                    disabled={!nginx.bridge_installed || nginxBusy !== null}
                    onChange={(e) => {
                      setNginxEnabled(e.target.checked);
                      setNginxError(null);
                    }}
                  />
                  <span>Enable External Nginx Bridge</span>
                </label>

                <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                  <div className={nginxTlsMode === "none" ? "md:col-span-2" : ""}>
                    <Label>TLS Mode</Label>
                    <Select
                      value={nginxTlsMode}
                      disabled={!nginx.bridge_installed || nginxBusy !== null}
                      onChange={(e) => {
                        setNginxTlsMode(e.target.value);
                        setNginxError(null);
                      }}
                    >
                      <option value="none">No TLS (HTTP only)</option>
                      <option value="certbot">Certbot (Let's Encrypt HTTP-01)</option>
                      <option value="wildcard">Existing wildcard certificate</option>
                    </Select>
                  </div>

                  {nginxTlsMode === "certbot" && (
                    <div>
                      <Label>Certbot Email *</Label>
                      <Input
                        type="email"
                        value={nginxCertbotEmail}
                        disabled={!nginx.bridge_installed || nginxBusy !== null}
                        onChange={(e) => {
                          setNginxCertbotEmail(e.target.value);
                          setNginxError(null);
                        }}
                        placeholder="ops@example.com"
                      />
                      {!nginx.certbot_found && (
                        <p className="mt-1 text-xs text-amber-600 dark:text-amber-400">
                          Certbot was not detected on this host. Install certbot before enabling Certbot TLS.
                        </p>
                      )}
                    </div>
                  )}

                  {nginxTlsMode === "wildcard" && (
                    <>
                      <div>
                        <Label>Wildcard Certificate Path *</Label>
                        <Input
                          value={nginxWildcardCert}
                          disabled={!nginx.bridge_installed || nginxBusy !== null}
                          onChange={(e) => {
                            setNginxWildcardCert(e.target.value);
                            setNginxError(null);
                          }}
                          placeholder="/etc/letsencrypt/live/example.com/fullchain.pem"
                        />
                      </div>
                      <div>
                        <Label>Wildcard Private Key Path *</Label>
                        <Input
                          value={nginxWildcardKey}
                          disabled={!nginx.bridge_installed || nginxBusy !== null}
                          onChange={(e) => {
                            setNginxWildcardKey(e.target.value);
                            setNginxError(null);
                          }}
                          placeholder="/etc/letsencrypt/live/example.com/privkey.pem"
                        />
                      </div>
                      <div className="md:col-span-2 text-xs text-slate-500">
                        Paths must be absolute Linux paths without <code className="font-mono">..</code> inside allowed certificate directories. Private key paths are never echoed back by the API.
                      </div>
                    </>
                  )}
                </div>

                {nginxValidationErrors.length > 0 && nginx.bridge_installed && (
                  <div className="rounded-lg border border-amber-500/40 bg-amber-500/10 p-3 text-xs text-amber-700 dark:text-amber-300 space-y-1">
                    {nginxValidationErrors.map((err, idx) => (
                      <div key={idx}>{err}</div>
                    ))}
                  </div>
                )}

                {nginxError && (
                  <div className="rounded-lg border border-rose-500/40 bg-rose-500/10 p-3 text-xs font-mono text-rose-600 dark:text-rose-300 break-words">
                    {nginxError}
                  </div>
                )}

                <div className="flex flex-wrap items-center gap-2">
                  <Button
                    disabled={
                      !conn?.connected ||
                      !nginx.bridge_installed ||
                      nginxBusy !== null ||
                      nginxValidationErrors.length > 0
                    }
                    onClick={handleSaveNginx}
                  >
                    {nginxBusy === "save" ? "Verifying bridge..." : "Save Nginx Proxy Settings"}
                  </Button>
                  {nginx.bridge_installed && (
                    <Button
                      variant="secondary"
                      disabled={!conn?.connected || nginxBusy !== null}
                      onClick={handleRecheckNginx}
                    >
                      <RefreshCw className="h-3.5 w-3.5" />
                      {nginxBusy === "check" ? "Checking..." : "Re-check Bridge"}
                    </Button>
                  )}
                </div>
              </div>
            </>
          )}
        </Card>
      </div>

      <Card className="p-5 space-y-4">
        <div className="flex items-center justify-between">
          <h2 className="text-sm font-semibold flex items-center gap-2">
            <Globe className="h-4 w-4 text-emerald-500" /> GoDaddy DNS & Direct HTTPS (Caddy Let's Encrypt :80/:443)
          </h2>
          <Badge tone={godaddy?.api_configured ? "success" : "info"}>
            {godaddy?.api_configured ? "GoDaddy API Active" : "Manual DNS / Ready"}
          </Badge>
        </div>
        <p className="text-xs text-slate-500">
          Use this for domains managed in GoDaddy (or any external DNS). With GoDaddy Production API keys, Orbix automatically manages A records. Without API keys, Direct HTTPS still works — point your GoDaddy A record to the Public IP below and forward ports 80/443 so Caddy issues free Let's Encrypt certificates.
        </p>

        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div>
            <Label>GoDaddy API Key (optional)</Label>
            <Input
              value={gdKey}
              onChange={(e) => setGdKey(e.target.value)}
              placeholder="Production API Key from developer.godaddy.com"
            />
          </div>
          <div>
            <Label>GoDaddy API Secret (optional)</Label>
            <Input
              type="password"
              value={gdSecret}
              onChange={(e) => setGdSecret(e.target.value)}
              placeholder="Encrypted at rest via DPAPI / AES-GCM"
            />
          </div>
          <div className="md:col-span-2">
            <Label>Server Public IPv4 (auto-detected: {godaddy?.detected_ip || "detecting..."})</Label>
            <Input
              value={gdPublicIP}
              onChange={(e) => setGdPublicIP(e.target.value)}
              placeholder="Leave blank to auto-detect public IPv4"
            />
          </div>
        </div>

        <Button
          disabled={busy}
          onClick={async () => {
            setBusy(true);
            try {
              const res = await getBridge().SetupGoDaddy({
                api_key: gdKey.trim(),
                api_secret: gdSecret.trim(),
                public_ip: gdPublicIP.trim(),
              });
              setGdKey("");
              setGdSecret("");
              if (res.public_ip) setGdPublicIP(res.public_ip);
              notify(
                res.api_configured
                  ? `GoDaddy API verified & Public IP saved (${res.public_ip})`
                  : `Direct HTTPS Public IP saved (${res.public_ip || "auto"})`
              );
              onRefresh();
            } catch (e) {
              notify(String(e), "err");
            } finally {
              setBusy(false);
            }
          }}
        >
          {busy ? "Saving..." : "Save GoDaddy / Direct HTTPS Settings"}
        </Button>
      </Card>

      <AgentTokensSection connected={Boolean(conn?.connected)} apps={apps} notify={notify} />
    </div>
  );
}
