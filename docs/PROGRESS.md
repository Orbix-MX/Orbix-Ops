# Verifiable Progress Log — Orbix Deploy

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
