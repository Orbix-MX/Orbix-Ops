# Prioritized Backlog — Orbix Deploy

Status legend: `[x]` Done · `[~]` In Progress · `[ ]` Pending

## Epic 0 — Discovery & Specifications
- [x] Inspect workspace and verify host toolchain (`go`, `git`, `uv`, `node`, `sqlc`).
- [x] Complete Product & Architecture Discovery with Product Owner.
- [x] Author `AGENTS.md`, `README.md`, `PRD.md`, `MVP_SCOPE.md`.
- [x] Author `ARCHITECTURE.md`, `SECURITY.md`, `DATA_MODEL.md`, `DEPLOYMENT_LIFECYCLE.md`.
- [x] Author initial ADRs (`ADR-0001` through `ADR-0005`), `ROADMAP.md`, `BACKLOG.md`, `TEST_PLAN.md`, `PROGRESS.md`.

## Epic 1 — Phase 1: Foundation (Vertical Slice 1)
- [x] Initialize Go repository, `.gitignore`, and modular folder structure.
- [x] Implement SQLite schema (`0001_init.sql`), embedded `goose` runner, `sqlc.yaml`, and typed repository adapters.
- [x] Implement core domain (`Application`, `Deployment` state machine, validation rules, typed domain errors).
- [x] Implement `ApplicationService` and `SystemService` (with `gopsutil` host info and audit trail writes).
- [x] Implement `orbixd` Admin HTTP API (`/api/v1/system/health`, `/api/v1/system/info`, `/api/v1/apps` CRUD) with Bearer auth and Host header validation.
- [x] Implement shared `pkg/contracts` (including `openapi.yaml`) and `pkg/client` SDK.
- [x] Implement `orbix` CLI (`init`, `doctor`, `status`, `version`, `apps create/list/inspect/delete`, `--json`).
- [x] Add GitHub Actions CI workflow (Windows + Ubuntu lint, test, cross-build) and run full unit + integration tests.

## Epic 2 — Phase 2: First Real Python Deployment
- [x] Implement Secret Manager (AES-256-GCM + Windows DPAPI / Linux `0600` keyfile) + Env/Secret API & CLI.
- [x] Implement Git CLI adapter with ephemeral `GIT_ASKPASS` (no tokens in URLs/logs).
- [x] Implement Python Runtime Engine (`Detect`, `ValidateHost`, `InstallDependencies`, `Build`, `ResolveLaunchSpec`) via `uv`.
- [x] Implement native Process Manager (Win32 Job Objects + Linux PGID), graceful shutdown, backoff, log piping, live `gopsutil` process metrics.
- [x] Implement rotating Log Manager + secret redactor + SSE streaming endpoint + `orbix logs --follow`.
- [x] Implement Port Allocator, HTTP Health Checker, and core Deployment Engine (`blue-green` & `recreate`).
- [x] Build & deploy real reference `examples/python-agent` (FastAPI + OpenAI-compatible LLM) end-to-end.
- [ ] Implement Managed Tool Provisioner (`caddy`, `cloudflared`, `uv` pinned SHA256 download — carries into Phase 3).

## Epic 3 — Phase 3: Public HTTPS Publishing
- [x] Provision managed `caddy` (`v2.11.9`) and `cloudflared` (`2026.12.0`) binaries with SHA256 verification.
- [x] Implement Caddy Reverse Proxy Manager (loopback HTTP proxy, Automatic HTTPS disabled, Admin API, `flush_interval: -1` streaming, atomic reload + snapshot).
- [x] Implement Cloudflare DNS Manager (scoped token, zone walk, conflict protection, Orbix-owned CNAME tracking).
- [x] Implement Cloudflare Tunnel Manager (`cloudflared` supervision via `TUNNEL_TOKEN` env var + explicit hostname ingress rules).
- [x] Add `orbix domains` and `orbix tunnel` API/SDK/CLI commands and verify live atomic blue-green routing through real Caddy.

## Epic 4 — Phase 4: CI/CD Webhooks, Jobs & Rollback
- [x] Implement isolated Webhook Ingress server (`127.0.0.1:9091`) with HMAC-SHA256 + delivery deduplication (`webhook_events`) + Caddy `/webhooks/*` route.
- [x] Implement durable `deployment_jobs` queue (`JobWorker`), per-app locks, in-flight cancellation, and boot-time recovery (`RecoverOnBoot`).
- [x] Implement release retention, atomic promotion, failure preservation, and `orbix deployments rollback`.
- [x] Implement optional `orbix.yaml` parser + JSON Schema (`pkg/contracts/orbix.schema.json`) with admin precedence and plaintext-secret rejection.

## Epic 5 — Phase 5: Go Runtime & Reference Agent
- [x] Implement Go Runtime Engine (`go.mod` detection, `go mod download`, `go build`, entrypoint auto-detection & custom `build_cmd`/`start_cmd`).
- [x] Build & deploy real reference `examples/go-agent` (OpenAI-compatible/Ollama, Bearer auth, graceful shutdown, `orbix.yaml`) with full GitHub webhook CI/CD & rollback validation.
- [x] Add `/api/v1/runtimes` endpoint and `orbix runtimes list/inspect` CLI commands.

## Epic 6 — Phase 6: Windows Desktop App (`orbix-desktop`)
- [x] Add optional NVIDIA GPU metrics adapter (`internal/adapter/metrics/gpu.go`) wired into `/api/v1/system/info` and `orbix status` (graceful no-op when absent).
- [x] Scaffold isolated Wails v2 + React 19 + TypeScript + Vite + Tailwind CSS module in `cmd/orbix-desktop` consuming strictly `pkg/client` (zero `internal/` imports).
- [x] Implement all 11 screens (Dashboard, Applications, New App Wizard, App Details, Deployments, Live SSE Logs, Domains, Env/Secrets, Runtimes, Live Monitoring, Server Settings) with Dark/Light mode.
- [x] Compile production `orbix-desktop.exe` via Wails v2 and verify UI shutdown independence from `orbixd`.

## Epic 7 — Phase 7: Hardening, Services & Installers
- [x] Implement Windows Service runner (`golang.org/x/sys/windows/svc`, `orbixd service install|uninstall|start|stop|status`) & hardened Linux `systemd` unit (`installers/linux/orbixd.service`).
- [x] Add online WAL-safe SQLite backup (`VACUUM INTO`, `/api/v1/system/backup`, `orbix backup`).
- [x] Build Windows Inno Setup installer (`installers/windows/orbix-deploy.iss` + `build-release.ps1`) & Linux Ubuntu/Debian install/uninstall scripts (`installers/linux/install.sh`, `uninstall.sh`).
- [x] Author operational guide (`docs/guides/OPERATIONS.md`), update CI/Release GitHub Actions workflows, and pass full multi-module verification.
