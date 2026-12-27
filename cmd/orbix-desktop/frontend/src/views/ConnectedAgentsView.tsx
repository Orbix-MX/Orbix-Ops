import React, { useCallback, useEffect, useRef, useState } from "react";
import {
  Activity,
  AlertTriangle,
  Ban,
  Bot,
  Copy,
  Info,
  PlugZap,
  RefreshCw,
  Terminal,
} from "lucide-react";
import {
  AgentSessionDTO,
  AgentSessionListResponse,
  extractErrorMessage,
  getBridge,
} from "../lib/orbix";
import { Badge, Button, Card } from "../components/ui";

const POLL_INTERVAL_MS = 5000;
const ENABLE_MCP_CMD = "orbix mcp configure --enable";

function formatClientDisplay(session: AgentSessionDTO): string {
  const name = (session.client_name || "").trim();
  const version = (session.client_version || "").trim();
  if (!name) {
    return "cliente no identificado";
  }
  return version ? `${name} v${version}` : name;
}

function formatDateTime(iso?: string | null): string {
  if (!iso) return "-";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "-";
  return date.toLocaleString();
}

type PendingAction =
  | { kind: "disconnect"; session: AgentSessionDTO }
  | { kind: "revoke"; session: AgentSessionDTO };

export function ConnectedAgentsView({
  connected,
  onSessionsUpdate,
  onOpenTokenSettings,
  notify,
}: {
  connected: boolean;
  onSessionsUpdate?: (data: AgentSessionListResponse) => void;
  onOpenTokenSettings?: () => void;
  notify: (msg: string, type?: "ok" | "err") => void;
}) {
  const [data, setData] = useState<AgentSessionListResponse | null>(null);
  const [loading, setLoading] = useState(connected);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [pendingAction, setPendingAction] = useState<PendingAction | null>(null);
  const [actionBusy, setActionBusy] = useState(false);

  const mountedRef = useRef(true);
  const inFlightRef = useRef(false);
  const queuedRefreshRef = useRef(false);
  const timerRef = useRef<number | null>(null);
  const onSessionsUpdateRef = useRef(onSessionsUpdate);
  onSessionsUpdateRef.current = onSessionsUpdate;

  const clearPollTimer = useCallback(() => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
  }, []);

  const fetchSessions = useCallback(
    async (opts?: { manual?: boolean }) => {
      if (!connected || !mountedRef.current) return;
      if (inFlightRef.current) {
        if (opts?.manual) {
          queuedRefreshRef.current = true;
        }
        return;
      }
      if (!opts?.manual && document.visibilityState !== "visible") return;

      clearPollTimer();
      inFlightRef.current = true;
      queuedRefreshRef.current = false;
      if (opts?.manual) {
        setRefreshing(true);
      }

      try {
        const res = await getBridge().ListAgentSessions();
        if (!mountedRef.current) return;
        setData(res);
        setError(null);
        onSessionsUpdateRef.current?.(res);
      } catch (e) {
        if (!mountedRef.current) return;
        setError(extractErrorMessage(e));
      } finally {
        inFlightRef.current = false;
        if (mountedRef.current) {
          if (queuedRefreshRef.current) {
            queuedRefreshRef.current = false;
            void fetchSessions({ manual: true });
          } else {
            setLoading(false);
            setRefreshing(false);
            if (connected && document.visibilityState === "visible") {
              timerRef.current = window.setTimeout(() => {
                void fetchSessions();
              }, POLL_INTERVAL_MS);
            }
          }
        }
      }
    },
    [connected, clearPollTimer]
  );

  useEffect(() => {
    mountedRef.current = true;

    if (!connected) {
      clearPollTimer();
      setLoading(false);
      return () => {
        mountedRef.current = false;
        clearPollTimer();
      };
    }

    const handleVisibilityChange = () => {
      if (document.visibilityState === "visible") {
        void fetchSessions();
      } else {
        clearPollTimer();
      }
    };

    document.addEventListener("visibilitychange", handleVisibilityChange);
    if (document.visibilityState === "visible") {
      void fetchSessions();
    }

    return () => {
      mountedRef.current = false;
      clearPollTimer();
      document.removeEventListener("visibilitychange", handleVisibilityChange);
    };
  }, [connected, fetchSessions, clearPollTimer]);

  useEffect(() => {
    if (!pendingAction) return;
    const onKeyDown = (ev: KeyboardEvent) => {
      if (ev.key === "Escape" && !actionBusy) {
        setPendingAction(null);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [pendingAction, actionBusy]);

  const handleConfirmAction = async () => {
    if (!pendingAction || actionBusy) return;
    setActionBusy(true);
    try {
      if (pendingAction.kind === "disconnect") {
        await getBridge().DisconnectAgentSession(pendingAction.session.id);
        notify(
          `Sesión desconectada (${pendingAction.session.token_name}). El agente puede volver a llamar mientras su token siga activo.`
        );
      } else {
        await getBridge().RevokeAgentToken(pendingAction.session.token_id);
        notify(`Token "${pendingAction.session.token_name}" revocado.`);
      }
      setPendingAction(null);
      await fetchSessions({ manual: true });
    } catch (e) {
      const msg = extractErrorMessage(e);
      setError(msg);
      notify(msg, "err");
    } finally {
      setActionBusy(false);
    }
  };

  const sessions = data?.items || [];
  const activity = data?.activity || [];
  const mcpEnabled = data?.mcp_enabled ?? true;

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight flex items-center gap-2">
            <Bot className="h-6 w-6 text-indigo-500" aria-hidden="true" />
            Agentes conectados
          </h1>
          <p className="text-sm text-slate-500 dark:text-slate-400">
            Supervisión solo admin de agentes MCP leyendo logs. Se actualiza cada 5 s mientras esta vista está visible.
          </p>
        </div>
        <div className="flex items-center gap-2 flex-wrap">
          {data && (
            <Badge tone={mcpEnabled ? (data.connected_count > 0 ? "success" : "neutral") : "warn"}>
              {mcpEnabled
                ? `${data.connected_count} conectado${data.connected_count === 1 ? "" : "s"}`
                : "MCP desactivado"}
            </Badge>
          )}
          {onOpenTokenSettings && (
            <Button variant="secondary" size="sm" onClick={onOpenTokenSettings}>
              Gestionar tokens
            </Button>
          )}
          <Button
            variant="secondary"
            size="sm"
            disabled={!connected || refreshing}
            onClick={() => void fetchSessions({ manual: true })}
          >
            <RefreshCw className={`h-3.5 w-3.5 ${refreshing ? "animate-spin" : ""}`} aria-hidden="true" />
            Actualizar
          </Button>
        </div>
      </div>

      {error && (
        <div
          role="alert"
          className="rounded-xl border border-rose-500/40 bg-rose-500/10 p-4 text-sm text-rose-600 dark:text-rose-300"
        >
          No se pudo consultar el estado de agentes conectados: {error}
        </div>
      )}

      {data && !mcpEnabled && (
        <Card className="p-5 border-amber-500/40 bg-amber-500/5 space-y-3">
          <div className="flex items-start gap-3">
            <Info className="h-5 w-5 text-amber-500 shrink-0 mt-0.5" aria-hidden="true" />
            <div className="space-y-2 flex-1 min-w-0">
              <h2 className="text-sm font-semibold text-amber-700 dark:text-amber-300">
                El servidor MCP de logs está desactivado
              </h2>
              <p className="text-xs text-slate-600 dark:text-slate-300">
                Para habilitarlo, ejecuta el siguiente comando en el host y reinicia <code className="font-mono">orbixd</code>:
              </p>
              <div className="flex items-center gap-2 flex-wrap">
                <code className="flex-1 min-w-[220px] font-mono text-xs bg-slate-950 text-slate-100 rounded-lg px-3 py-2 overflow-x-auto">
                  {ENABLE_MCP_CMD}
                </code>
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={() => {
                    navigator.clipboard?.writeText(ENABLE_MCP_CMD);
                    notify("Comando copiado al portapapeles.");
                  }}
                >
                  <Copy className="h-3.5 w-3.5" aria-hidden="true" /> Copiar
                </Button>
              </div>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Después de habilitarlo, reinicia el servicio <code className="font-mono">orbixd</code> para iniciar el listener MCP.
              </p>
            </div>
          </div>
        </Card>
      )}

      {pendingAction && (
        <Card className="p-4 border-amber-500/50 bg-amber-500/10 space-y-3">
          <div role="alertdialog" aria-labelledby="agent-action-confirm-title" aria-describedby="agent-action-confirm-desc">
            <div className="flex items-start gap-2.5">
              <AlertTriangle className="h-4 w-4 text-amber-500 shrink-0 mt-0.5" aria-hidden="true" />
              <div className="space-y-1.5 flex-1">
                <h2 id="agent-action-confirm-title" className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                  {pendingAction.kind === "disconnect"
                    ? `¿Desconectar la sesión del token "${pendingAction.session.token_name}"?`
                    : `¿Revocar el token "${pendingAction.session.token_name}"?`}
                </h2>
                <p id="agent-action-confirm-desc" className="text-xs text-slate-700 dark:text-slate-300">
                  {pendingAction.kind === "disconnect"
                    ? "Esto corta las llamadas y seguimientos abiertos y cierra la sesión actual, pero no impide que el agente vuelva a llamar con el mismo token. Para bloquear futuras llamadas, revoca el token."
                    : `Se revocará inmediatamente el token ${pendingAction.session.token_id}. Se cortarán los seguimientos abiertos y el agente ya no podrá autenticarse con este token.`}
                </p>
                <div className="flex items-center gap-2 pt-1.5">
                  <Button
                    size="sm"
                    variant="danger"
                    disabled={actionBusy}
                    onClick={() => void handleConfirmAction()}
                  >
                    {actionBusy
                      ? "Procesando..."
                      : pendingAction.kind === "disconnect"
                      ? "Confirmar desconexión"
                      : "Confirmar revocación"}
                  </Button>
                  <Button
                    size="sm"
                    variant="secondary"
                    disabled={actionBusy}
                    onClick={() => setPendingAction(null)}
                  >
                    Cancelar
                  </Button>
                </div>
              </div>
            </div>
          </div>
        </Card>
      )}

      {/* Active & Recent Sessions */}
      <Card className="overflow-hidden">
        <div className="px-4 py-3 border-b flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-sm font-semibold flex items-center gap-2">
              <Terminal className="h-4 w-4 text-indigo-500" aria-hidden="true" />
              Sesiones activas y recientes
            </h2>
            <p className="text-xs text-slate-500 dark:text-slate-400">
              Desconectar corta las lecturas en curso, pero no impide que el agente vuelva a llamar; para bloquearlo, revoca su token.
            </p>
          </div>
          <span className="text-xs text-slate-500">{sessions.length} registradas</span>
        </div>

        <div className="overflow-x-auto">
          <table className="w-full text-sm text-left">
            <thead className="bg-slate-50 dark:bg-slate-900/60 text-xs uppercase text-slate-500 border-b">
              <tr>
                <th className="px-4 py-2.5">Cliente</th>
                <th className="px-4 py-2.5">Token</th>
                <th className="px-4 py-2.5">Origen</th>
                <th className="px-4 py-2.5">Conectado / Última actividad</th>
                <th className="px-4 py-2.5">Llamadas por herramienta</th>
                <th className="px-4 py-2.5">Apps leídas</th>
                <th className="px-4 py-2.5">Follows abiertos</th>
                <th className="px-4 py-2.5 text-right">Acciones</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-200 dark:divide-slate-800">
              {loading && !data ? (
                <tr>
                  <td colSpan={8} className="px-4 py-8 text-center text-sm text-slate-500">
                    Cargando sesiones de agentes...
                  </td>
                </tr>
              ) : sessions.length === 0 ? (
                <tr>
                  <td colSpan={8} className="px-4 py-8 text-center text-sm text-slate-500">
                    No hay agentes conectados en este momento.
                  </td>
                </tr>
              ) : (
                sessions.map((session) => {
                  const toolEntries = Object.entries(session.calls_by_tool || {}).sort(([a], [b]) =>
                    a.localeCompare(b)
                  );
                  const appsRead = session.apps_read || [];
                  return (
                    <tr key={session.id} className="align-top">
                      <td className="px-4 py-3">
                        <div className="flex items-center gap-2 flex-wrap">
                          <span className="font-medium text-slate-900 dark:text-slate-100 break-words">
                            {formatClientDisplay(session)}
                          </span>
                          <Badge tone={session.connected ? "success" : "neutral"}>
                            {session.connected ? "Conectado" : "Inactivo"}
                          </Badge>
                        </div>
                        <div className="text-[11px] font-mono text-slate-500 mt-0.5">{session.id}</div>
                      </td>
                      <td className="px-4 py-3">
                        <div className="font-medium text-slate-900 dark:text-slate-100 break-words">
                          {session.token_name || "-"}
                        </div>
                        <div className="text-[11px] font-mono text-slate-500">{session.token_id}</div>
                      </td>
                      <td className="px-4 py-3 font-mono text-xs text-slate-600 dark:text-slate-300">
                        {session.remote_addr || "-"}
                      </td>
                      <td className="px-4 py-3 text-xs text-slate-600 dark:text-slate-300 space-y-0.5 whitespace-nowrap">
                        <div>Desde: {formatDateTime(session.connected_at)}</div>
                        <div className="text-slate-500">Última: {formatDateTime(session.last_activity_at)}</div>
                      </td>
                      <td className="px-4 py-3 text-xs">
                        {toolEntries.length === 0 ? (
                          <span className="text-slate-500">Sin llamadas</span>
                        ) : (
                          <div className="flex flex-wrap gap-1">
                            {toolEntries.map(([tool, count]) => (
                              <Badge key={tool} tone="neutral" className="font-mono text-[11px]">
                                {tool}: {count}
                              </Badge>
                            ))}
                          </div>
                        )}
                      </td>
                      <td className="px-4 py-3 text-xs">
                        {appsRead.length === 0 ? (
                          <span className="text-slate-500">Ninguna</span>
                        ) : (
                          <div className="flex flex-wrap gap-1">
                            {appsRead.map((appName) => (
                              <Badge key={appName} tone="info" className="font-mono text-[11px]">
                                {appName}
                              </Badge>
                            ))}
                          </div>
                        )}
                      </td>
                      <td className="px-4 py-3 font-mono text-xs">
                        <Badge tone={session.open_follows > 0 ? "info" : "neutral"}>
                          {session.open_follows}
                        </Badge>
                      </td>
                      <td className="px-4 py-3 text-right">
                        <div className="flex justify-end gap-1.5 flex-wrap">
                          <Button
                            size="sm"
                            variant="secondary"
                            disabled={actionBusy}
                            onClick={() => setPendingAction({ kind: "disconnect", session })}
                            title="Corta las llamadas abiertas; no impide que el agente vuelva a llamar"
                          >
                            <PlugZap className="h-3.5 w-3.5" aria-hidden="true" /> Desconectar
                          </Button>
                          <Button
                            size="sm"
                            variant="danger"
                            disabled={actionBusy}
                            onClick={() => setPendingAction({ kind: "revoke", session })}
                            title="Revoca el token para impedir futuras llamadas"
                          >
                            <Ban className="h-3.5 w-3.5" aria-hidden="true" /> Revocar token
                          </Button>
                        </div>
                      </td>
                    </tr>
                  );
                })
              )}
            </tbody>
          </table>
        </div>
      </Card>

      {/* 24h Activity History by Token */}
      <Card className="overflow-hidden">
        <div className="px-4 py-3 border-b flex items-center justify-between gap-2">
          <div>
            <h2 className="text-sm font-semibold flex items-center gap-2">
              <Activity className="h-4 w-4 text-emerald-500" aria-hidden="true" />
              Actividad de las últimas 24 horas por token
            </h2>
            <p className="text-xs text-slate-500 dark:text-slate-400">
              Resumen de lecturas auditadas por MCP, incluyendo agentes que ya se desconectaron.
            </p>
          </div>
          <span className="text-xs text-slate-500">{activity.length} tokens con actividad</span>
        </div>

        <div className="overflow-x-auto">
          <table className="w-full text-sm text-left">
            <thead className="bg-slate-50 dark:bg-slate-900/60 text-xs uppercase text-slate-500 border-b">
              <tr>
                <th className="px-4 py-2.5">Token</th>
                <th className="px-4 py-2.5">Llamadas</th>
                <th className="px-4 py-2.5">Entradas leídas</th>
                <th className="px-4 py-2.5">Apps</th>
                <th className="px-4 py-2.5">Última actividad</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-200 dark:divide-slate-800">
              {activity.length === 0 ? (
                <tr>
                  <td colSpan={5} className="px-4 py-8 text-center text-sm text-slate-500">
                    Sin actividad MCP registrada en las últimas 24 horas.
                  </td>
                </tr>
              ) : (
                activity.map((item) => (
                  <tr key={item.token_id}>
                    <td className="px-4 py-2.5">
                      <div className="font-medium text-slate-900 dark:text-slate-100 break-words">
                        {item.token_name || "-"}
                      </div>
                      <div className="text-[11px] font-mono text-slate-500">{item.token_id}</div>
                    </td>
                    <td className="px-4 py-2.5 font-mono text-xs">{item.calls}</td>
                    <td className="px-4 py-2.5 font-mono text-xs">{item.entries}</td>
                    <td className="px-4 py-2.5 text-xs">
                      {!item.apps || item.apps.length === 0 ? (
                        <span className="text-slate-500">-</span>
                      ) : (
                        <div className="flex flex-wrap gap-1">
                          {item.apps.map((appName) => (
                            <Badge key={appName} tone="neutral" className="font-mono text-[11px]">
                              {appName}
                            </Badge>
                          ))}
                        </div>
                      )}
                    </td>
                    <td className="px-4 py-2.5 text-xs text-slate-600 dark:text-slate-300 whitespace-nowrap">
                      {formatDateTime(item.last_activity_at)}
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </Card>
    </div>
  );
}
