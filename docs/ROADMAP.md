# Implementation Roadmap — Orbix Deploy

## Phase 0 — Discovery & Architecture (Completed)
- Architectural analysis, risk identification, and Product Owner decisions.
- Product specification (`PRD.md`, `MVP_SCOPE.md`), Architecture, Security Threat Model, Data Model, Deployment Lifecycle, and ADRs 0001–0005.
- Roadmap, Backlog, and Test Plan.

## Phase 1 — Foundation (Vertical Slice 1)
- Repository initialization, Go module, modular hexagonal structure, GitHub Actions CI (Windows & Linux).
- Pure-Go SQLite (`modernc.org/sqlite`) + embedded `goose` migrations + `sqlc` typed queries.
- Core domain entities, validation, and deployment state machine.
- `orbixd` daemon with structured `slog` logging, config/path resolution, and authenticated loopback Admin API (`/api/v1/system/*`, `/api/v1/apps/*`).
- Shared `pkg/contracts` and `pkg/client` Go SDK.
- `orbix` CLI (`init`, `doctor`, `status`, `version`, `apps create/list/inspect/delete`, `--json`, `--verbose`).
- Unit & real SQLite/HTTP integration test suite.

## Phase 2 — First Real Local Deployment (Python)
- Secret Manager (AES-256-GCM + Windows DPAPI / Linux `0600` keyfile) + Env/Secret API & CLI.
- Git CLI adapter (public & private repos via ephemeral `GIT_ASKPASS`).
- Managed tool downloader (`uv` pinned + SHA256 verification).
- Python Runtime Engine (`pyproject.toml` / `requirements.txt`, isolated per-release `.venv`).
- Native Process Manager (Win32 Job Objects on Windows; Process Groups on Linux), graceful shutdown, restart backoff, stdout/stderr capture.
- Rotating Log Manager with secret redaction and live SSE streaming (`orbix logs --follow`).
- Port Allocator + HTTP Health Checker + Basic Deployment Engine (`blue-green` & `recreate`).
- Reference **Python AI Agent** (`examples/python-agent`) deployed and verified locally.

## Phase 3 — Real Public HTTPS Publishing
- Managed `caddy` & `cloudflared` binary provisioning.
- Caddy Reverse Proxy Manager (Admin API loopback proxy, automatic rollback on bad config, SSE/WebSocket support).
- Cloudflare DNS Manager (scoped API token, explicit Orbix-owned CNAME tracking).
- Cloudflare Tunnel Manager (remotely-managed tunnel lifecycle, explicit hostname ingress to Caddy).
- CLI commands: `orbix domains add/list/remove`, `orbix tunnel setup/status`.
- **Milestone**: Python AI Agent live on public HTTPS custom domain responding to real LLM calls.

## Phase 4 — Continuous Deployment (CI/CD) & Rollback
- Isolated public Webhook Ingress listener (`127.0.0.1:9091`) exposed via Caddy/Tunnel.
- GitHub webhook HMAC-SHA256 verification, replay deduplication (`webhook_events`), branch filtering.
- Persistent `deployment_jobs` queue with concurrency locks, cancellation, timeouts, and crash recovery.
- Versioned release retention, atomic promotion, automatic preservation on failure, and `orbix deployments rollback`.
- Optional `orbix.yaml` declarative manifest + JSON Schema validation.
- CLI commands: `orbix deploy`, `orbix deployments list/inspect/rollback/cancel`, `orbix webhook configure/status`.

## Phase 5 — Go Runtime & Second Reference Agent
- Go Runtime Engine (`go.mod` detection, dependency fetch, binary compilation, custom entrypoint).
- Reference **Go AI Agent** (`examples/go-agent`) using OpenAI-compatible LLM backend.
- Full E2E CI/CD validation for Go: GitHub push → webhook → build → health check → promote → rollback.

## Phase 6 — Windows Desktop Application (`orbix-desktop`)
- Wails v2 + React + TypeScript + Vite + Tailwind CSS + shadcn/ui consuming `pkg/client` via Go bindings.
- Screens: Dashboard, Applications, New App Wizard, App Details, Deployments, Live Logs (SSE), Domains, Env/Secrets, Runtimes, Monitoring (host + process + optional NVML GPU), Server Settings.
- Light/dark themes and verification that closing the GUI never stops running apps.

## Phase 7 — Hardening, Native Services & Release
- Native OS service runners: Windows Service (`NT SERVICE\orbixd`) & Linux `systemd` unit.
- Boot-time state reconciliation (re-attach/restart desired apps, Caddy, and tunnel after OS reboot).
- Installers: Windows Inno Setup/WiX installer & Ubuntu/Debian install/update/uninstall script.
- Full cross-platform E2E suite (Windows + Ubuntu/Debian), backup/restore documentation, and final MVP acceptance sign-off.
