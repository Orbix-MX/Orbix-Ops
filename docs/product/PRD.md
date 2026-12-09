# Product Requirements Document (PRD) — Orbix Deploy

## 1. Vision & Problem Statement
Self-hosting AI agents, MCP servers, Python APIs, and Go services on personal workstations, GPU rigs, or small Linux/Windows servers currently forces a tradeoff:
- **Container PaaS platforms** (Coolify, Dokku) require Docker/Linux and add friction for Windows hosts and native GPU access.
- **Manual scripts / systemd / NSSM** lack zero-downtime promotion, versioned rollbacks, secret encryption, automated HTTPS publishing, and GitHub push-to-deploy.

**Orbix Deploy** delivers a self-hosted PaaS experience natively on Windows and Linux without Docker as a mandatory dependency, while preserving clean extensibility for container runtimes later.

## 2. Target Users
- Independent AI engineers and developers hosting agents, MCP servers, and APIs on their own Windows/Linux hardware (including local GPU machines).
- Small teams running internal tools or prototypes on dedicated servers without Kubernetes/Docker overhead.
- *Explicit MVP trust assumption*: Single-operator / trusted administrator deploying trusted repositories.

## 3. Core Capabilities

| Domain | Functional Requirements |
| :--- | :--- |
| **Application Management** | CRUD applications with desired configuration separated from observed runtime state; support Python and Go runtimes, working directory, install/build/start commands, port allocation, env vars, secrets, health checks, restart policies, and deploy strategy (`blue-green` or `recreate`). |
| **Runtime Engine** | Auto-detect and build Python (`pyproject.toml`/`requirements.txt` via `uv`) and Go (`go.mod` via Go toolchain) projects into isolated per-release directories; produce OS-agnostic `LaunchSpec`. |
| **Process Supervision** | Supervise persistent process trees natively (Windows Job Objects; Linux Process Groups), graceful shutdown with timeout, exponential restart backoff, stdout/stderr capture, orphan detection, and reboot recovery. |
| **Deployment Engine** | Immutable versioned releases, explicit state machine, per-app concurrency lock, health-check gating before promotion, atomic proxy switch, rollback to previous release, retention cleanup, and cancellation. |
| **Git & CI/CD** | Clone/fetch public and private GitHub repos using ephemeral credentials (`GIT_ASKPASS`), receive HMAC-verified GitHub webhooks on an isolated ingress listener, deduplicate deliveries, and enqueue persistent deployment jobs. |
| **Public Publishing** | Manage Caddy as internal HTTP loopback reverse proxy (supporting HTTP streaming & WebSockets), manage Cloudflare DNS CNAME records (strictly scoped to Orbix-owned records), and supervise a remotely-managed `cloudflared` tunnel exposing opt-in hostnames over HTTPS. |
| **Observability** | Rotating file-based logs with live SSE streaming, historical tail/filter, and secret redaction; host and per-process CPU/RAM/disk/uptime metrics via `gopsutil` (optional NVML GPU adapter). |
| **Security & Secrets** | Local Admin API authentication (Bearer token), encrypted secrets at rest (AES-256-GCM with OS-protected KEK), strict separation of admin API vs. webhook ingress, audit trail. |
| **Interfaces** | Shared versioned HTTP API (`/api/v1/*`) consumed identically by `orbix` CLI (Cobra, `--json`, scriptable) and `orbix-desktop` (Wails v2 + React). Optional `orbix.yaml` declarative manifest. |
| **Distribution** | Native service installation (`Windows Service` + Inno Setup/WiX installer; Linux `systemd` install/update/uninstall script). |

## 4. Non-Functional Requirements
- **Headless reliability**: `orbixd` operates without an active GUI session and auto-starts on OS reboot.
- **Low idle footprint**: Single static-style Go binary (no CGO) with minimal idle CPU/memory overhead.
- **Cross-platform parity**: Core workflows work consistently on Windows 10/11, Windows Server 2022, and Ubuntu/Debian Linux (AMD64, ARM64-ready).
- **Safe defaults**: No public exposure by default, no plaintext secrets on disk or logs, no destructive data deletion on uninstall.
- **Reconciled state**: Never trust persisted `Running` state blindly after a crash or reboot; reconcile against live OS processes and proxy routes on startup.
