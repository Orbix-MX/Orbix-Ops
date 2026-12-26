import React from "react";
import { AlertTriangle, Info } from "lucide-react";
import { ProxyStatusDTO, TunnelStatusDTO } from "../lib/orbix";
import { Select } from "./ui";

export function DomainExposeModeSelect({
  value,
  onChange,
  proxyStatus,
  className,
}: {
  value: string;
  onChange: (value: string) => void;
  proxyStatus?: ProxyStatusDTO | null;
  className?: string;
}) {
  const nginxEnabled = Boolean(proxyStatus?.nginx?.enabled);

  return (
    <Select value={value} onChange={(e) => onChange(e.target.value)} className={className}>
      <option value="cloudflare_tunnel">Cloudflare Tunnel (HTTPS, zero open ports)</option>
      <option value="direct_https">Direct HTTPS (GoDaddy / External DNS + Caddy :80/:443)</option>
      <option value="nginx_https" disabled={!nginxEnabled}>
        External Nginx (VPS :80/:443){!nginxEnabled ? " — Enable in Proxy settings" : ""}
      </option>
      <option value="local_only">Local Caddy Only (HTTP)</option>
    </Select>
  );
}

export function DomainExposeModeNotices({
  value,
  proxyStatus,
  tunnel,
  onOpenProxySettings,
  onOpenSettings,
}: {
  value: string;
  proxyStatus?: ProxyStatusDTO | null;
  tunnel?: TunnelStatusDTO | null;
  onOpenProxySettings?: () => void;
  onOpenSettings?: () => void;
}) {
  const nginxSupported = proxyStatus ? proxyStatus.nginx.supported : true;
  const nginxEnabled = Boolean(proxyStatus?.nginx?.enabled);
  const tunnelUnconfigured = tunnel !== null && tunnel !== undefined && !tunnel.configured;

  const showTunnelWarning = value === "cloudflare_tunnel" && tunnelUnconfigured;
  const showNginxSelectedWarning = value === "nginx_https" && !nginxEnabled;
  const showNginxDisabledHint = !nginxEnabled && value !== "nginx_https";

  if (!showTunnelWarning && !showNginxSelectedWarning && !showNginxDisabledHint) {
    return null;
  }

  return (
    <div className="space-y-2 pt-1">
      {showTunnelWarning && (
        <div className="rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-300 flex flex-wrap items-center justify-between gap-2">
          <span className="flex items-center gap-1.5">
            <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
            Cloudflare Tunnel is not configured yet. Set up your tunnel before exposing domains via Cloudflare Tunnel.
          </span>
          {(onOpenSettings || onOpenProxySettings) && (
            <button
              type="button"
              onClick={onOpenSettings || onOpenProxySettings}
              className="font-medium underline hover:opacity-80 cursor-pointer"
            >
              Configure in Server Settings
            </button>
          )}
        </div>
      )}

      {showNginxSelectedWarning && (
        <div className="rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-300 flex flex-wrap items-center justify-between gap-2">
          <span className="flex items-center gap-1.5">
            <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
            {nginxSupported
              ? "External Nginx bridge is not enabled yet. Enable it before attaching nginx_https domains."
              : "External Nginx (VPS :80/:443) is only available on Linux hosts."}
          </span>
          {nginxSupported && onOpenProxySettings && (
            <button
              type="button"
              onClick={onOpenProxySettings}
              className="font-medium underline hover:opacity-80 cursor-pointer"
            >
              Open Server Settings › Proxy
            </button>
          )}
        </div>
      )}

      {showNginxDisabledHint && (
        <div className="text-xs text-slate-500 dark:text-slate-400 flex flex-wrap items-center gap-1.5">
          <Info className="h-3.5 w-3.5 shrink-0 text-slate-400" />
          {nginxSupported ? (
            <>
              <span>External Nginx (VPS :80/:443) is disabled until enabled in</span>
              {onOpenProxySettings ? (
                <button
                  type="button"
                  onClick={onOpenProxySettings}
                  className="text-indigo-600 dark:text-indigo-400 hover:underline font-medium cursor-pointer"
                >
                  Server Settings › Proxy
                </button>
              ) : (
                <span className="font-medium">Server Settings › Proxy</span>
              )}
              <span>.</span>
            </>
          ) : (
            <span>External Nginx (VPS :80/:443) is only available on Linux hosts.</span>
          )}
        </div>
      )}
    </div>
  );
}
