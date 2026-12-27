import React, { useEffect, useState } from "react";
import {
  Activity,
  Bot,
  Box,
  Download,
  Globe,
  KeyRound,
  Layers,
  LayoutDashboard,
  LogOut,
  Moon,
  PlusCircle,
  Rocket,
  Settings,
  Sun,
  Terminal,
} from "lucide-react";
import {
  AgentSessionListResponse,
  ApplicationDTO,
  ConnectionInfo,
  DesktopBuildInfo,
  DomainDTO,
  GoDaddyStatusDTO,
  ProxyStatusDTO,
  RuntimeInfoDTO,
  SystemInfoResponse,
  TunnelStatusDTO,
  UpdateStatusDTO,
  WebSessionInfo,
  getBridge,
  getWebSession,
  isWebMode,
  logoutWeb,
  onWebUnauthorized,
} from "./lib/orbix";
import { Badge, Button } from "./components/ui";
import { ApplicationsView, DashboardView, NewAppWizardView } from "./views/DashboardAndApps";
import { AppDetailView, DeploymentsView, LogsView } from "./views/AppDetailAndDeployments";
import { DomainsView, EnvSecretsView, MonitoringView, RuntimesView, SettingsView } from "./views/InfraAndSettings";
import { ConnectedAgentsView } from "./views/ConnectedAgentsView";
import { LoginView } from "./views/LoginView";

type Screen =
  | "dashboard"
  | "apps"
  | "wizard"
  | "app-detail"
  | "deployments"
  | "logs"
  | "agents"
  | "domains"
  | "env"
  | "runtimes"
  | "monitoring"
  | "settings";

export default function App() {
  const webMode = isWebMode();
  const [screen, setScreen] = useState<Screen>("dashboard");
  const [dark, setDark] = useState(() => localStorage.getItem("orbix-theme") !== "light");
  const [webAuthChecked, setWebAuthChecked] = useState(!webMode);
  const [webSession, setWebSession] = useState<WebSessionInfo | null>(null);
  const [sessionNotice, setSessionNotice] = useState<string | null>(null);
  const [conn, setConn] = useState<ConnectionInfo | null>(null);
  const [sysInfo, setSysInfo] = useState<SystemInfoResponse | null>(null);
  const [apps, setApps] = useState<ApplicationDTO[]>([]);
  const [domains, setDomains] = useState<DomainDTO[]>([]);
  const [tunnel, setTunnel] = useState<TunnelStatusDTO | null>(null);
  const [godaddy, setGodaddy] = useState<GoDaddyStatusDTO | null>(null);
  const [proxyStatus, setProxyStatus] = useState<ProxyStatusDTO | null>(null);
  const [runtimes, setRuntimes] = useState<RuntimeInfoDTO[]>([]);
  const [agentSessions, setAgentSessions] = useState<AgentSessionListResponse | null>(null);
  const [updateStatus, setUpdateStatus] = useState<UpdateStatusDTO | null>(null);
  const [desktopBuild, setDesktopBuild] = useState<DesktopBuildInfo | null>(null);
  const [dismissedUpdateBanner, setDismissedUpdateBanner] = useState(false);
  const [selectedApp, setSelectedApp] = useState<ApplicationDTO | null>(null);
  const [editingDraft, setEditingDraft] = useState<ApplicationDTO | null>(null);
  const [toast, setToast] = useState<{ msg: string; type: "ok" | "err" } | null>(null);

  useEffect(() => {
    document.documentElement.classList.toggle("dark", dark);
    localStorage.setItem("orbix-theme", dark ? "dark" : "light");
  }, [dark]);

  const notify = (msg: string, type: "ok" | "err" = "ok") => {
    setToast({ msg, type });
    setTimeout(() => setToast((cur) => (cur?.msg === msg ? null : cur)), 5000);
  };

  const refreshAll = async () => {
    try {
      const api = getBridge();
      const c = await api.GetConnectionInfo();
      setConn(c);
      if (!c.connected) return;

      const [sys, appRes, domRes, tun, gd, proxy, rts, upd, deskBuild, agentSess] = await Promise.all([
        api.GetSystemInfo(),
        api.ListApps(),
        api.ListDomains(""),
        api.GetTunnelStatus(),
        api.GetGoDaddyStatus().catch(() => null),
        api.GetProxyStatus().catch(() => null),
        api.ListRuntimes(),
        api.GetUpdateStatus().catch(() => null),
        api.GetDesktopBuildInfo().catch(() => null),
        api.ListAgentSessions().catch(() => null),
      ]);
      setSysInfo(sys);
      setApps(appRes.items || []);
      setDomains(domRes.items || []);
      setTunnel(tun);
      setGodaddy(gd);
      setProxyStatus(proxy);
      setRuntimes(rts.items || []);
      setUpdateStatus(upd);
      setDesktopBuild(deskBuild);
      setAgentSessions(agentSess);

      if (selectedApp) {
        const fresh = (appRes.items || []).find((a) => a.id === selectedApp.id);
        if (fresh) setSelectedApp(fresh);
      }
    } catch (e) {
      setConn({ connected: false, data_dir: "", admin_addr: "127.0.0.1:9090", error: String(e) });
    }
  };

  useEffect(() => {
    if (!webMode) {
      refreshAll();
      return;
    }

    const unsub = onWebUnauthorized(() => {
      setWebSession(null);
      setSessionNotice("Your session expired. Sign in again to continue.");
    });

    getWebSession()
      .then((sess) => {
        if (sess.authenticated) {
          setWebSession(sess);
          setSessionNotice(null);
          refreshAll();
        } else {
          setWebSession(null);
        }
      })
      .catch((err) => {
        setWebSession(null);
        setSessionNotice(err instanceof Error ? err.message : String(err));
      })
      .finally(() => setWebAuthChecked(true));

    return unsub;
  }, [webMode]);

  const openSettings = () => setScreen("settings");

  const openProxySettings = () => {
    setScreen("settings");
    setTimeout(() => {
      document.getElementById("proxy-nginx-settings")?.scrollIntoView({ behavior: "smooth", block: "start" });
    }, 60);
  };

  const openAgentTokensSettings = () => {
    setScreen("settings");
    setTimeout(() => {
      document.getElementById("agent-tokens-settings")?.scrollIntoView({ behavior: "smooth", block: "start" });
    }, 60);
  };

  const handleAppUpdated = (updated: ApplicationDTO) => {
    setApps((prev) => prev.map((a) => (a.id === updated.id ? updated : a)));
    setSelectedApp((prev) => (prev && prev.id === updated.id ? updated : prev));
  };

  const handleWebLogout = async () => {
    await logoutWeb();
    setWebSession(null);
    setConn(null);
    setSysInfo(null);
    setApps([]);
    setDomains([]);
    setAgentSessions(null);
    setSelectedApp(null);
    setSessionNotice("Signed out.");
  };

  useEffect(() => {
    if (!conn?.connected || (screen !== "dashboard" && screen !== "apps")) return;
    let active = true;
    let inFlight = false;
    let timer: number | null = null;

    const schedule = () => {
      if (!active || document.visibilityState !== "visible") return;
      timer = window.setTimeout(() => {
        void pollDashboard();
      }, 5000);
    };

    const pollDashboard = async () => {
      if (!active || inFlight || document.visibilityState !== "visible") return;
      inFlight = true;
      try {
        const api = getBridge();
        const appRes = await api.ListApps();
        if (!active) return;
        setApps(appRes.items || []);
        if (screen === "dashboard") {
          const sess = await api.ListAgentSessions().catch(() => null);
          if (!active) return;
          if (sess) setAgentSessions(sess);
        }
      } catch {
        // ignore transient poll errors
      } finally {
        inFlight = false;
        schedule();
      }
    };

    const onVisibility = () => {
      if (document.visibilityState === "visible") {
        void pollDashboard();
      } else if (timer !== null) {
        window.clearTimeout(timer);
        timer = null;
      }
    };

    document.addEventListener("visibilitychange", onVisibility);
    schedule();
    return () => {
      active = false;
      if (timer !== null) window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [conn?.connected, screen]);

  const navItems: Array<{ id: Screen; label: string; icon: React.ComponentType<{ className?: string }> }> = [
    { id: "dashboard", label: "Dashboard", icon: LayoutDashboard },
    { id: "apps", label: "Applications", icon: Box },
    { id: "wizard", label: "New App Wizard", icon: PlusCircle },
    { id: "deployments", label: "Deployments", icon: Rocket },
    { id: "logs", label: "Live Logs", icon: Terminal },
    { id: "agents", label: "Agentes conectados", icon: Bot },
    { id: "domains", label: "Domains", icon: Globe },
    { id: "env", label: "Env & Secrets", icon: KeyRound },
    { id: "runtimes", label: "Runtimes", icon: Layers },
    { id: "monitoring", label: "Monitoring", icon: Activity },
    { id: "settings", label: "Server Settings", icon: Settings },
  ];

  if (webMode) {
    if (!webAuthChecked) {
      return (
        <div className="min-h-screen flex items-center justify-center bg-slate-50 dark:bg-[#0b0f19] text-sm text-slate-500">
          Checking session...
        </div>
      );
    }
    if (!webSession?.authenticated) {
      return (
        <LoginView
          dark={dark}
          onToggleDark={() => setDark((d) => !d)}
          sessionNotice={sessionNotice}
          onLoggedIn={(sess) => {
            setWebSession(sess);
            setSessionNotice(null);
            refreshAll();
          }}
        />
      );
    }
  }

  return (
    <div className="flex h-screen overflow-hidden">
      {/* Sidebar */}
      <aside className="w-60 shrink-0 border-r bg-white dark:bg-[#0f1624] flex flex-col">
        <div className="h-14 px-4 border-b flex items-center justify-between">
          <div className="flex items-center gap-2 font-bold tracking-tight">
            <div className="h-7 w-7 rounded-lg bg-indigo-600 text-white flex items-center justify-center text-sm">
              O
            </div>
            <span>Orbix Deploy</span>
          </div>
          <button
            onClick={() => setDark((d) => !d)}
            className="p-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 text-slate-500"
            title="Toggle Light / Dark mode"
          >
            {dark ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
          </button>
        </div>

        <nav className="flex-1 p-2.5 space-y-0.5 overflow-y-auto">
          {navItems.map((item) => {
            const Icon = item.icon;
            const active = screen === item.id || (screen === "app-detail" && item.id === "apps");
            if (webMode) {
    if (!webAuthChecked) {
      return (
        <div className="min-h-screen flex items-center justify-center bg-slate-50 dark:bg-[#0b0f19] text-sm text-slate-500">
          Checking session...
        </div>
      );
    }
    if (!webSession?.authenticated) {
      return (
        <LoginView
          dark={dark}
          onToggleDark={() => setDark((d) => !d)}
          sessionNotice={sessionNotice}
          onLoggedIn={(sess) => {
            setWebSession(sess);
            setSessionNotice(null);
            refreshAll();
          }}
        />
      );
    }
  }

  return (
              <button
                key={item.id}
                onClick={() => {
                  if (item.id === "wizard") setEditingDraft(null);
                  setScreen(item.id);
                }}
                className={`w-full flex items-center justify-between gap-2 px-3 py-2 rounded-lg text-sm font-medium transition-colors ${
                  active
                    ? "bg-indigo-600 text-white"
                    : "text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800/70"
                }`}
              >
                <span className="flex items-center gap-2.5 min-w-0">
                  <Icon className="h-4 w-4 shrink-0" />
                  <span className="truncate">{item.label}</span>
                </span>
                {item.id === "agents" && agentSessions && agentSessions.connected_count > 0 && (
                  <span
                    className={`rounded-full px-1.5 py-0.5 text-[11px] font-semibold leading-none ${
                      active
                        ? "bg-white/20 text-white"
                        : "bg-emerald-500/15 text-emerald-700 dark:text-emerald-400"
                    }`}
                  >
                    {agentSessions.connected_count}
                  </span>
                )}
              </button>
            );
          })}
        </nav>

        <div className="p-3 border-t text-xs space-y-1.5">
          <div className="flex items-center justify-between">
            <span className="text-slate-500">Daemon</span>
            <Badge tone={conn?.connected ? "success" : "danger"}>
              {conn?.connected ? "Online" : "Offline"}
            </Badge>
          </div>
          <div className="flex items-center justify-between">
            <span className="font-mono text-[11px] text-slate-400 truncate">
              {conn?.admin_addr || "127.0.0.1:9090"}
            </span>
            {sysInfo?.version && (
              <span className="font-mono text-[11px] text-slate-500">v{sysInfo.version}</span>
            )}
          </div>
          {updateStatus?.update_available && updateStatus.latest && (
            <button
              onClick={() => setScreen("settings")}
              className="w-full mt-1 flex items-center justify-between px-2 py-1 rounded-md bg-indigo-500/15 text-indigo-600 dark:text-indigo-300 hover:bg-indigo-500/25 text-[11px] font-medium transition-colors"
            >
              <span className="flex items-center gap-1">
                <Download className="h-3 w-3" /> Update v{updateStatus.latest.version}
              </span>
              <span>View</span>
            </button>
          )}
          {webMode && webSession?.username && (
            <div className="pt-1.5 mt-1 border-t flex items-center justify-between gap-2">
              <span className="text-[11px] text-slate-500 truncate">
                Web · <span className="font-mono text-slate-300 dark:text-slate-200">{webSession.username}</span>
              </span>
              <button
                onClick={handleWebLogout}
                className="inline-flex items-center gap-1 px-2 py-1 rounded-md text-[11px] text-slate-500 hover:text-rose-500 hover:bg-slate-100 dark:hover:bg-slate-800 transition-colors"
                title="Sign out"
              >
                <LogOut className="h-3 w-3" /> Sign out
              </button>
            </div>
          )}
        </div>
      </aside>

      {/* Main Content */}
      <main className="flex-1 overflow-y-auto p-6 bg-slate-50 dark:bg-[#0b0f19]">
        {!conn?.connected && screen !== "settings" && (
          <div className="mb-5 rounded-xl border border-rose-500/40 bg-rose-500/10 p-4 flex items-center justify-between text-sm">
            <div>
              <strong className="text-rose-500">Cannot reach orbixd daemon.</strong>{" "}
              <span className="text-slate-600 dark:text-slate-300">
                Ensure <code className="font-mono">orbix init</code> and <code className="font-mono">orbixd serve</code> are running.
              </span>
            </div>
            <div className="flex gap-2">
              <Button size="sm" variant="secondary" onClick={refreshAll}>
                Retry
              </Button>
              <Button size="sm" onClick={() => setScreen("settings")}>
                Settings
              </Button>
            </div>
          </div>
        )}

        {conn?.connected && updateStatus?.update_available && updateStatus.latest && !dismissedUpdateBanner && (
          <div className="mb-5 rounded-xl border border-indigo-500/40 bg-indigo-500/10 p-4 flex flex-wrap items-center justify-between gap-3 text-sm">
            <div className="flex items-center gap-2.5">
              <Download className="h-4 w-4 text-indigo-500 shrink-0" />
              <div>
                <strong className="text-indigo-600 dark:text-indigo-300">
                  Orbix Deploy v{updateStatus.latest.version} is available
                </strong>{" "}
                <span className="text-slate-600 dark:text-slate-300">
                  (running v{updateStatus.current_version}). Verified via SHA256SUMS.txt from{" "}
                  <code className="font-mono text-xs">{updateStatus.policy.repo}</code>.
                </span>
              </div>
            </div>
            <div className="flex items-center gap-2">
              <Button size="sm" onClick={() => setScreen("settings")}>
                Review &amp; Update
              </Button>
              <Button size="sm" variant="secondary" onClick={() => setDismissedUpdateBanner(true)}>
                Dismiss
              </Button>
            </div>
          </div>
        )}

        {screen === "dashboard" && (
          <DashboardView
            sysInfo={sysInfo}
            apps={apps}
            domains={domains}
            tunnel={tunnel}
            proxyStatus={proxyStatus}
            agentSessions={agentSessions}
            onSelectApp={(a) => {
              setSelectedApp(a);
              setScreen("app-detail");
            }}
            onNewApp={() => {
              setEditingDraft(null);
              setScreen("wizard");
            }}
            onOpenAgents={() => setScreen("agents")}
            onRefresh={refreshAll}
          />
        )}

        {screen === "apps" && (
          <ApplicationsView
            apps={apps}
            onSelectApp={(a) => {
              setSelectedApp(a);
              setScreen("app-detail");
            }}
            onEditDraft={(a) => {
              setEditingDraft(a);
              setScreen("wizard");
            }}
            onNewApp={() => {
              setEditingDraft(null);
              setScreen("wizard");
            }}
            onRefresh={refreshAll}
            notify={notify}
          />
        )}

        {screen === "wizard" && (
          <NewAppWizardView
            editingApp={editingDraft}
            domains={domains}
            proxyStatus={proxyStatus}
            tunnel={tunnel}
            onOpenProxySettings={openProxySettings}
            onOpenSettings={openSettings}
            onCreated={(created) => {
              setEditingDraft(null);
              refreshAll();
              setSelectedApp(created);
              setScreen("app-detail");
            }}
            onCancel={() => {
              setEditingDraft(null);
              setScreen("apps");
            }}
            notify={notify}
          />
        )}

        {screen === "app-detail" && selectedApp && (
          <AppDetailView
            app={selectedApp}
            proxyStatus={proxyStatus}
            tunnel={tunnel}
            onOpenProxySettings={openProxySettings}
            onOpenSettings={openSettings}
            onBack={() => setScreen("apps")}
            onEditDraft={(a) => {
              setEditingDraft(a);
              setScreen("wizard");
            }}
            onRefreshApps={refreshAll}
            onAppUpdated={handleAppUpdated}
            notify={notify}
          />
        )}

        {screen === "deployments" && <DeploymentsView apps={apps} notify={notify} />}
        {screen === "logs" && (
          <LogsView apps={apps} notify={notify} onAppUpdated={handleAppUpdated} />
        )}
        {screen === "agents" && (
          <ConnectedAgentsView
            connected={Boolean(conn?.connected)}
            onSessionsUpdate={setAgentSessions}
            onOpenTokenSettings={openAgentTokensSettings}
            notify={notify}
          />
        )}
        {screen === "domains" && (
          <DomainsView
            apps={apps}
            domains={domains}
            proxyStatus={proxyStatus}
            tunnel={tunnel}
            onOpenProxySettings={openProxySettings}
            onOpenSettings={openSettings}
            onRefresh={refreshAll}
            notify={notify}
          />
        )}
        {screen === "env" && <EnvSecretsView apps={apps} notify={notify} />}
        {screen === "runtimes" && <RuntimesView runtimes={runtimes} onRefresh={refreshAll} />}
        {screen === "monitoring" && (
          <MonitoringView sysInfo={sysInfo} apps={apps} onRefreshSystem={refreshAll} />
        )}
        {screen === "settings" && (
          <SettingsView
            conn={conn}
            apps={apps}
            tunnel={tunnel}
            godaddy={godaddy}
            proxyStatus={proxyStatus}
            onProxyStatusChange={setProxyStatus}
            updateStatus={updateStatus}
            desktopBuild={desktopBuild}
            webSession={webSession}
            onWebLogout={handleWebLogout}
            onReconnect={async (d, a) => {
              try {
                const c = await getBridge().Reconnect(d, a);
                setConn(c);
                if (c.connected) {
                  notify("Connected to orbixd!");
                  refreshAll();
                } else {
                  notify(c.error || "Connection failed", "err");
                }
              } catch (e) {
                notify(String(e), "err");
              }
            }}
            onRefresh={refreshAll}
            notify={notify}
          />
        )}

        {toast && (
          <div
            className={`fixed bottom-5 right-5 z-50 max-w-md rounded-xl border px-4 py-3 text-sm shadow-lg ${
              toast.type === "err"
                ? "bg-rose-950/95 border-rose-500/50 text-rose-100"
                : "bg-slate-900/95 border-emerald-500/50 text-slate-100"
            }`}
          >
            {toast.msg}
          </div>
        )}
      </main>
    </div>
  );
}
