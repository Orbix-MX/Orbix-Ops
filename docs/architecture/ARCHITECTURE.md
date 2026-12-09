# System Architecture — Orbix Deploy

## 1. Architectural Style
Orbix Deploy is a **modular monolith** built in Go with pragmatic hexagonal boundaries:
- **Single daemon (`orbixd`)** owns all state, scheduling, process supervision, networking adapters, and persistence.
- **Two thin clients (`orbix` CLI and `orbix-desktop`)** share `pkg/contracts` and `pkg/client` over the versioned Admin HTTP API (`/api/v1/*`).
- **Zero microservices** for the MVP; domain logic stays isolated from SQLite, HTTP, OS process syscalls, Git, Caddy, and Cloudflare.

## 2. High-Level Component Diagram

```mermaid
flowchart LR
    subgraph Clients["Clients (Interactive / Automation)"]
        CLI["orbix CLI (Cobra)"]
        UI["orbix-desktop (Wails v2 + React)"]
    end

    subgraph Host["Host OS (Windows / Linux)"]
        subgraph Daemon["orbixd Daemon (Windows Service / systemd)"]
            AdminAPI["Admin API (127.0.0.1:9090, Bearer Auth)"]
            WebhookAPI["Webhook Ingress (127.0.0.1:9091, HMAC)"]
            Services["Application Services (Apps, Deploy, Logs, Metrics, Domains)"]
            Core["Domain Core (Entities, State Machines, Rules)"]
            SQLite[("SQLite (WAL, modernc.org/sqlite)")]
            Secrets["Secret Manager (AES-256-GCM + DPAPI/Keyfile)"]
            ProcMgr["Process Manager (Win32 Job Objects / Linux PGID)"]
            Runtimes["Runtime Engine (Python/uv, Go)"]
        end

        Caddy["Caddy (Internal HTTP Reverse Proxy 127.0.0.1:20180)"]
        Cloudflared["cloudflared (Remotely-Managed Tunnel)"]
        Apps["Managed Native Apps (127.0.0.1:<ephemeral_port>)"]
    end

    Internet(("Internet / GitHub")) -->|HTTPS| CF["Cloudflare Edge (TLS Termination + DNS)"]
    CF -->|QUIC/HTTP2 Tunnel| Cloudflared
    Cloudflared -->|HTTP + Host header| Caddy
    Caddy -->|Proxy / SSE / WS| Apps
    Caddy -->|"POST /webhooks/github"| WebhookAPI

    CLI -->|"HTTP + SSE"| AdminAPI
    UI -->|"HTTP + SSE"| AdminAPI
    AdminAPI --> Services
    WebhookAPI --> Services
    Services --> Core
    Services --> SQLite
    Services --> Secrets
    Services --> ProcMgr
    Services --> Runtimes
    Services -->|"Admin API 127.0.0.1:2019"| Caddy
    ProcMgr --> Apps
```

## 3. Repository Layout (Pragmatic Hexagonal Go)

```text
orbix-deploy/
├── cmd/
│   ├── orbixd/              # Headless daemon entrypoint
│   ├── orbix/               # Cobra CLI entrypoint
│   └── orbix-desktop/       # Wails v2 + React desktop app (Phase 6)
├── internal/
│   ├── core/                # Pure domain entities, value objects, state machines, errors
│   ├── service/             # Use-case orchestration & consumer-side port interfaces
│   ├── adapter/
│   │   ├── storage/sqlite/  # SQLite DB bootstrap, embedded goose migrations, sqlc queries & repos
│   │   ├── runtime/         # Python (uv) & Go runtimes (Phase 2 & 5)
│   │   ├── process/         # Windows Job Objects & Linux PGID process managers (Phase 2)
│   │   ├── proxy/caddy/     # Caddy Admin API adapter (Phase 3)
│   │   ├── dns/cloudflare/  # Cloudflare DNS CNAME manager (Phase 3)
│   │   ├── tunnel/          # cloudflared lifecycle & tunnel config (Phase 3)
│   │   ├── git/             # Git CLI + ephemeral GIT_ASKPASS adapter (Phase 2)
│   │   ├── secrets/         # AES-256-GCM + OS key protection (Phase 2)
│   │   ├── logs/            # Rotating log files, SSE broadcaster, redactor (Phase 2)
│   │   └── metrics/         # gopsutil + optional NVML adapter (Phase 2/6)
│   ├── api/                 # Chi HTTP router, auth middleware, Admin & Webhook servers
│   ├── config/              # Config loading, OS standard paths (ProgramData / /var/lib/orbix)
│   └── platform/            # OS-specific service & path helpers
├── pkg/
│   ├── contracts/           # Versioned API request/response DTOs & OpenAPI contracts
│   └── client/              # Shared Go HTTP/SSE client used by CLI & Desktop
├── migrations/              # Versioned SQL migrations (embedded in orbixd)
├── examples/                # Real reference AI agents (python-agent, go-agent)
├── tests/                   # Cross-module integration & E2E suites
├── installers/              # Windows installer & Linux systemd install scripts
└── docs/                    # Product, Architecture, ADRs, Roadmap, Backlog, Test Plan
```

## 4. Key Architectural Invariants
1. **Desired State vs. Observed State**: Configuration (`applications`) is persisted separately from live runtime truth (`process_instances`, health checks). On startup, `orbixd` reconciles persisted state against actual OS processes.
2. **Runtime vs. Process Manager Boundary**: Runtimes build immutable releases and output a `LaunchSpec`. Process Managers own PIDs, process trees, graceful shutdown, restart policies, and log pipes.
3. **Network Isolation**: Admin API (`127.0.0.1:9090`) and Caddy Admin API (`127.0.0.1:2019`) are never exposed via Cloudflare Tunnel. Only the dedicated Webhook Ingress (`127.0.0.1:9091`) and user app routes are routed by Caddy.
4. **Managed Tooling**: `caddy`, `cloudflared`, and `uv` binaries are managed as pinned, SHA256-verified executables inside the Orbix data directory; `git` and `go` are validated on the host via `orbix doctor`.
