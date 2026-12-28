# Verifiable Progress Log — Orbix Deploy

## 2026-12-27 — Read-only MCP access to live logs for AI agents (phases 0–4)
- Plan: `docs/plans/mcp-agent-logs.md`; decision: ADR-0007. Phase 5 (stdio bridge, remote exposure, MCP resources) is not started.
- Migrations 0010 (`applications.agent_log_access`, off for existing apps) and 0011 (`agent_tokens`).
- `orbixd`: opt-in listener on `127.0.0.1:9093/mcp` with `list_log_apps`, `get_logs`, `follow_logs` and `get_deployment_log`; in-memory live buffer with cursors in `logs.Manager`; agent session registry.
- Admin API, CLI (`orbix apps agent-logs`, `orbix agents tokens|sessions`, `orbix mcp`) and UI (Live Logs switch, agent tokens, connected agents, Dashboard counter).
- Verified on Windows with a real `orbixd`, a deployed Node app and Claude Code as the MCP client, plus the Web UI in a browser. On Linux (WSL) only the new unit/integration tests ran. **Not verified**: `-race` (runs in CI), the Wails desktop window and a VPS.

## 2026-12-25 — Existing VPS Nginx as public edge (`nginx_https`) — implemented, pending VPS verification
- Plan: `docs/plans/nginx-proxy.md`; bridge contract: `docs/architecture/nginx-bridge-protocol.md`.
- New expose mode `nginx_https`: host Nginx terminates `:80`/`:443` + TLS and proxies to the embedded Caddy edge (`127.0.0.1:20180`); blue-green deploys never reload Nginx. No SQLite migration (runtime settings in `system_settings`; installer paths in `config.json` → `nginx`).
- `internal/adapter/proxy/nginx`: canonical vhost renderer (no `default_server`/catch-all/socket options), atomic writes with rollback, `systemd_path`/`sudo`/`direct` helper transports, certbot two-phase flow, reconcile, non-blocking status.
- `internal/service` + `internal/api`: `POST /api/v1/proxy/nginx/setup` (probe before persisting, disable blocked by active domains, async reconcile on TLS change), `GET /api/v1/proxy/status`, collision → `409` without persisting the domain; `orbixd` reconciles managed vhosts on boot. CLI: `orbix proxy status`, `orbix proxy nginx configure`.
- `installers/linux/setup-nginx-bridge.sh` + root helper `orbix-nginx-reload` (python3 stdlib) + `.path`/`.service` units; `uninstall.sh` removes the bridge without deleting vhosts or certificates.
- Web/Desktop: Settings › Proxy card (activation, TLS mode, bridge state), `External Nginx` expose mode, fix of `domainExposeMode` hydration when editing an app.
- Verified on Windows dev machine with unit/integration tests (fake helper transport, Python helper with fake `nginx`/`systemctl`/`certbot`). **Not yet verified on a real Ubuntu VPS** (plan verification steps 1b and 2–9, including no-regression `curl` checks of existing sites).

## 2026-12-21 — Node.js and npm
- Added Node.js detection, npm installation and build, supervised launch, runtime diagnostics, wizard and CLI support. Migration 0008 replaces the runtime column without dropping the parent table.
- Windows integration test `TestNodeDeployE2E` exercises explicit local and automatic Git deployments, HTTP checks, rollback and a failed build. Linux execution remains unverified.

## 2026-12-21 — Built-in Opt-In Web UI for VPS Deployment
- **Embedded Web Console (`internal/webui/`, `internal/api/web_auth.go`, `internal/api/web_server.go`, `cmd/orbixd/main.go`)**:
  - Reused the `orbix-desktop` React frontend via a dual-mode bridge (`cmd/orbix-desktop/frontend/src/lib/orbix.ts`) supporting both Wails v2 bindings and browser `fetch` + `EventSource` SSE against `orbixd`.
  - Added an opt-in, disabled-by-default Web UI listener (`web.enabled`, `web.addr` defaulting to `127.0.0.1:9092`) embedded directly into `orbixd` (`//go:embed all:dist`) so VPS deployments need only one binary, while keeping the loopback Admin API (`127.0.0.1:9090`) strictly isolated.
  - Implemented dedicated username/password authentication (`internal/config/password.go` using stdlib PBKDF2-HMAC-SHA256, 600,000 iterations, fail-closed startup), `HttpOnly; SameSite=Strict` (+ `Secure` under HTTPS/proxy) session cookies, `X-Orbix-CSRF` + `Origin` validation on mutating requests, optional `web.allowed_hosts` allowlist, per-IP login rate limiting (5 failures / 15 min), and security headers (CSP, HSTS, `X-Frame-Options: DENY`).
  - Added CLI management commands (`orbix web status|configure|set-password|enable|disable`) and `LoginView` + web-aware UI adaptations in `App.tsx`, `DashboardAndApps.tsx`, and `InfraAndSettings.tsx`.
  - Updated `npm run build` (`scripts/sync-webui.mjs`), `.github/workflows/release.yml`, `installers/windows/build-release.ps1`, `docs/guides/UBUNTU.md`, and `docs/architecture/SECURITY.md`.

## 2026-12-16 — Application Drafts & Pre-Deploy Validation Gate
- **Draft Applications (`migrations/0007_application_drafts.sql`, `internal/core/application.go`, `internal/service/app_service.go`, `internal/service/deploy_service.go`)**:
  - Added persistent `is_draft` support across SQLite (`0007_application_drafts.sql`), `sqlc`, domain core (`ValidateDraft`, `ValidationIssues`), Admin API (`is_draft`, `deploy_ready`, `validation_errors`), OpenAPI contracts, CLI (`orbix apps create --draft`, `orbix apps update [--draft|--publish]`), and `orbix-desktop`.
  - Allows saving incomplete Git or Local Folder applications as drafts while still enforcing security boundaries (rejects embedded credentials in `repo_url`, path traversal in `working_dir`, null bytes, and invalid DB enums).
  - Enforces full domain and host validation (`ValidateForDeploy`) prior to any deployment, webhook trigger, or boot recovery — rejecting invalid/incomplete drafts with HTTP `400 validation_error` without creating deployment records, and automatically clearing `is_draft` upon successful promotion or explicit finalization.
  - Updated `orbix-desktop` New Application Wizard to save drafts at any step, edit/resume existing drafts, display real-time validation checklists, and disable `Deploy` across Applications, App Details, and Deployments until all configuration is valid.
  - Verified with unit tests (`internal/core`), E2E Admin API integration tests (`internal/api/draft_app_test.go`), desktop Go tests, and frontend TypeScript/Vite build.

## 2026-12-14 — Self-Update Service (orbixd, orbix CLI & orbix-desktop)
- **Self-Update Engine (`internal/core/update.go`, `internal/adapter/updater/`, `internal/service/update_service.go`, `internal/api/handlers_update.go`)**:
  - Consumes GitHub Releases generated by `.github/workflows/release.yml` (`SHA256SUMS.txt` + platform `.zip`/`.tar.gz`) from `Orbix-MX/Orbix-Ops` (public by default; optional encrypted GitHub token via `system_secrets` or `ORBIX_UPDATE_TOKEN` without leaking `Authorization` across CDN redirects).
  - Enforces strict SHA-256 verification before extraction, allowlisted extraction with Zip/Tar Slip & symlink protection, pre-swap binary validation, transactional `.orbix-bak` backup & rollback, and hybrid apply mode (atomic in-place replacement + detached Windows Service / Desktop restart when writable; verified staging + exact `sudo bash .../install.sh` command when protected under Linux `systemd` `ProtectSystem=strict`).
  - Defaults to `manual` notify mode (background periodic checks every 6h + non-intrusive CLI/Desktop notices) with configurable `auto` and `disabled` modes, `stable`/`prerelease` channels, and audit logging.
  - Integrated across Admin API (`/api/v1/system/update`, `/check`, `/config`, `/apply`), OpenAPI contracts, Go SDK (`pkg/client`), `orbixd` background loop, `orbix update [status|check|apply|config]` (including `--standalone` CLI upgrade and separate-directory CLI sync), `orbix-desktop` (notification banner, sidebar version badge, Settings Self-Update panel, and `RestartDesktop`), and `installers/windows/build-release.ps1` (`-ldflags` version injection for `orbix-desktop.exe`).
  - Verified with unit tests (`internal/core`, `internal/adapter/updater`, `internal/service`), E2E Admin API integration test (`internal/api/update_test.go`), desktop Go tests, frontend TypeScript/Vite build, and binary compilation.

## 2026-12-14 — Local Folder Deployment Support (No GitHub/Azure Required)
- **Local Folder Source (`migrations/0006_local_folder_source.sql`, `internal/core/application.go`, `internal/adapter/source/local.go`)**:
  - Added `source_type` (`git` | `local`) and `local_path` across SQLite, `sqlc`, domain core, Admin API (`/api/v1/apps`), OpenAPI contracts, CLI (`orbix apps create --local-path`), and `orbix-desktop` (New App Wizard with native folder picker `SelectDirectory`, Applications list, Dashboard, and App Details).
  - Local folder deployments copy immutable release snapshots into `<releasesDir>/<appID>/rNNNN-xxxx` (excluding `.git`, `.venv`, `venv`, `__pycache__`, caches, and external symlinks) with deterministic SHA-256 snapshot fingerprints, preserving `blue-green`, `recreate`, health checks, and `rollback`.
  - GitHub/Azure configurations and functions (repo URL, branch, private Git PAT endpoints/UI, CI/CD webhooks, and `auto_deploy`) are omitted in UI/CLI and rejected/disabled at the service layer for `local` applications.
  - Verified with unit tests (`internal/core`, `internal/adapter/source`), full E2E integration test (`internal/api/local_deploy_test.go`), desktop Go tests, and frontend TypeScript/Vite build.

## 2026-12-09 — Post-MVP Enhancements: Azure Repos & Dual External DNS (GoDaddy + Cloudflare)
- **GoDaddy DNS & Direct HTTPS (`migrations/0005_phase7_direct_https_godaddy.sql`, `internal/adapter/dns/godaddy/`, `internal/adapter/proxy/caddy/manager.go`)**:
  - Added three domain exposure modes (`cloudflare_tunnel`, `direct_https`, `local_only`) across SQLite, domain core, Admin API (`/api/v1/dns/godaddy/setup`, `/api/v1/dns/godaddy/status`, `/api/v1/domains`), SDK, CLI (`orbix dns godaddy setup|status`, `orbix domains add --mode`), and `orbix-desktop` (Settings, Domains, App Details, New App Wizard).
  - Caddy keeps its loopback edge (`127.0.0.1:20180`) for Cloudflare Tunnel / local routes and conditionally binds `:443` with Automatic HTTPS (Let's Encrypt) only when at least one `direct_https` route is active.
  - Supports both automated GoDaddy DNS API v1 `A`-record management (with unmanaged conflict protection & managed cleanup) and manual `A`-record fallback (displaying auto-detected or configured public IPv4) for GoDaddy accounts without Production API access or any other external DNS provider.
  - Verified with unit tests (`internal/adapter/dns/godaddy`) and end-to-end API integration test (`internal/api/godaddy_test.go`).
- **Azure DevOps Repos Support**: Per-app encrypted Git PAT storage (`/api/v1/apps/{idOrName}/git-token`), `-c credential.helper=` isolation for `GIT_ASKPASS`, dumb-HTTP fallback clone, and Azure DevOps `git.pushed` webhook endpoint (`/webhooks/azure/{appID}`). Validated live with a private Azure DevOps Python 3.13 FastAPI AI agent.

## 2026-12-09 — Phase 7 (Native OS Services, Installers, Backup & Release Hardening) Completed

All **8 implementation phases (Phases 0–7)** of the Orbix Deploy MVP are now implemented and verified.

### Phase 7 Completed & Verified
- **Native Windows Service (`internal/platform/service_windows.go`, `cmd/orbixd/main.go`)**: Full `golang.org/x/sys/windows/svc` integration with automatic SCM detection, `C:\ProgramData\OrbixDeploy` default service directory, automatic crash recovery actions (5s/15s/30s), headless JSON file logging, and `orbixd service install|uninstall|start|stop|status`.
- **Online WAL-Safe SQLite Backup (`internal/adapter/storage/sqlite/backup.go`)**: Atomic `VACUUM INTO` backup exposed via `POST /api/v1/system/backup`, `pkg/client.Backup`, and `orbix backup [--output]`, verified via live backup-and-restore integration test.
- **Linux Installers (`installers/linux/`)**: Hardened `orbixd.service` (`systemd`, non-root `orbix` user, `ProtectSystem=strict`, `NoNewPrivileges=true`), `install.sh` (fresh install & safe upgrade), and `uninstall.sh` (never deletes `/var/lib/orbix` without explicit `--purge` confirmation).
- **Windows Installer (`installers/windows/`)**: Inno Setup 6 script (`orbix-deploy.iss`) registering `OrbixDeploy` Windows Service, installing `orbix-desktop.exe` and optional `orbix.exe` in `PATH`, preserving `C:\ProgramData\OrbixDeploy` on uninstall, plus reproducible `build-release.ps1`.
- **CI, Release & Operations**: Updated `.github/workflows/ci.yml` (core + Windows desktop + Go agent + cross-compile), added `.github/workflows/release.yml` (tagged multi-platform release artifacts + SHA256SUMS), and authored [docs/guides/OPERATIONS.md](file:///c:/Repos/Server-Host/docs/guides/OPERATIONS.md).

---

## Complete Phase History (Phases 0–6)
- **Phase 6**: Windows Desktop App (`cmd/orbix-desktop`, Wails v2.17.2 + React 19 + TS + Vite + Tailwind CSS, 11 screens, Dark/Light mode, SSE live logs, `bin/orbix-desktop.exe`) + optional NVIDIA GPU telemetry (`internal/adapter/metrics/gpu.go`).
- **Phase 5**: Go Runtime Engine (`internal/adapter/runtime/golang`), `examples/go-agent`, `/api/v1/runtimes`, `orbix runtimes list/inspect`.
- **Phase 4**: Isolated Webhook Ingress (`127.0.0.1:9091`), HMAC-SHA256 + anti-replay, durable `JobWorker`, Rollback, Cancel, `RecoverOnBoot`, `orbix.yaml` + JSON Schema.
- **Phase 3**: SHA256-verified `caddy v2.11.9` & `cloudflared 2026.12.0`, Caddy loopback proxy, Cloudflare DNS & Tunnel adapters, `orbix domains` & `orbix tunnel`.
- **Phase 2**: Secret Manager (AES-256-GCM + DPAPI/keyfile), Git CLI (`GIT_ASKPASS`), Python Runtime (`uv`), Log Manager (SSE + redaction), Native Process Manager (Win32 Job Objects / Linux PGID), Deployment Engine, `examples/python-agent`.
- **Phases 0–1**: Full specifications & ADRs, pure-Go SQLite + `goose` + `sqlc`, domain core, Admin API, SDK, CLI, CI.
