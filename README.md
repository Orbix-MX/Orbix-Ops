# Orbix Deploy

**Self-hosted, cross-platform PaaS for native applications and AI services — without requiring Docker.**

[![Go](https://img.shields.io/badge/Go-1.24%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Platforms](https://img.shields.io/badge/Platforms-Windows%20%7C%20Linux-4F46E5)](#supported-platforms)
[![License: MIT](https://img.shields.io/badge/License-MIT-10B981.svg)](LICENSE)

**Orbix Deploy** lets you deploy, supervise, monitor, and publicly publish native **Python (`uv`), Go and Node.js (npm)** applications, AI agents, MCP servers, persistent workers, and direct-GPU workloads on **Windows 10/11**, **Windows Server 2022**, and **Ubuntu/Debian Linux** — with zero Docker overhead.

---

## Key Features

- **Native Execution (No Docker Required):** Runs Python (`uv` isolated per-release virtualenvs), Node.js services and compiled Go binaries directly on the host with full hardware & NVIDIA GPU access.
- **Immutable Releases & Safe Deployments:** Versioned release directories, automatic port allocation, HTTP health checks, **`blue-green`** (zero-downtime APIs) and **`recreate`** (exclusive GPU/port workloads) strategies, plus one-click **Rollback** and automatic **Boot Recovery**.
- **GitHub, Azure DevOps Repos & GitLab:** Public and private HTTPS repositories via ephemeral `GIT_ASKPASS` (PATs are encrypted at rest and never stored in Git URLs, `.git/config`, or logs).
- **CI/CD Webhooks:** Isolated public webhook listener (`127.0.0.1:9091`) supporting **GitHub** (HMAC-SHA256 + anti-replay) and **Azure DevOps Service Hooks** (`git.pushed` with Basic Auth / token verification) backed by a durable SQLite job queue.
- **Dual Public HTTPS Publishing:**
  - **Cloudflare Tunnel (`cloudflare_tunnel`):** Zero open inbound ports (`Internet → Cloudflare → cloudflared → Caddy → App`) with automated managed CNAME DNS records.
  - **Direct HTTPS (`direct_https`):** Automatic Let's Encrypt TLS on `:80/:443` via Caddy, with optional automated **GoDaddy DNS API v1** `A`-record management or manual DNS `A` record for any registrar.
  - **Local Caddy (`local_only`):** Local loopback reverse proxy for internal/dev routing.
- **Real-Time Observability:** Rotating file logs with live **SSE streaming** and automatic secret redaction, plus live host & per-process CPU, RAM, disk, uptime, restart count, and optional NVIDIA GPU/VRAM telemetry.
- **Security by Default:** Loopback-only Admin API (`127.0.0.1:9090`) with 256-bit Bearer token & strict `Host` validation, AES-256-GCM encrypted secrets (Windows DPAPI / Linux `0600` keyfile), zero-CGO pure-Go SQLite (`WAL` + online `VACUUM INTO` backups), and append-only audit logs.

---

## Architecture Overview

Orbix Deploy is built as a **modular monolith** with hexagonal boundaries and ships as **three independent executables**:

| Binary | Role |
| :--- | :--- |
| **`orbixd`** | Headless daemon (Windows Service / Linux `systemd`). Owns SQLite state, deployments, runtimes, native process trees (Win32 Job Objects / Linux PGIDs), logs, Caddy, `cloudflared`, and webhooks. |
| **`orbix`** | Cross-platform Cobra CLI sharing `pkg/client` (`--json`, `--verbose`, `--non-interactive`, consistent exit codes). |
| **`orbix-desktop`** | Native Windows GUI (**Wails v2 + React + TypeScript + Tailwind CSS**, Dark/Light mode) acting purely as a thin client of `orbixd`. Closing the UI never stops deployed apps. |

```mermaid
flowchart LR
    CLI["orbix CLI"] -->|HTTP Loopback + Bearer| API["orbixd Admin API\n127.0.0.1:9090"]
    UI["orbix-desktop\n(Wails + React)"] -->|HTTP Loopback + Bearer| API

    subgraph Host["Windows Server / Linux Host"]
        API --> Core["Deployment, Runtime,\nProcess & Secret Engines"]
        Core --> DB[("SQLite WAL\n+ AES-256-GCM Secrets")]
        Core --> Apps["Managed Native Apps\n(Python uv / Go / GPU)"]
        Core --> Caddy["Caddy Reverse Proxy\n:20180 / :443"]
        WH["Isolated Webhook Ingress\n127.0.0.1:9091"] --> Core
        CF["cloudflared\n(optional)"] --> Caddy
        Caddy --> Apps
        Caddy --> WH
    end

    Internet(("Internet HTTPS")) -->|Cloudflare Tunnel| CF
    Internet -->|GoDaddy / Direct DNS :443| Caddy
```

---

## Supported Platforms

| Platform | Architecture | Service Manager | Persistent Data Dir |
| :--- | :--- | :--- | :--- |
| **Windows 10 / 11** & **Windows Server 2022** | `amd64` (`arm64`-ready) | Windows Service (`OrbixDeploy`) | `C:\ProgramData\OrbixDeploy` |
| **Ubuntu / Debian Linux** | `amd64`, `arm64` | `systemd` (`orbixd.service`) | `/var/lib/orbix` |

**Host Prerequisites:**
- **Git** installed in the system `PATH`.
- **For Python apps:** [`uv`](https://docs.astral.sh/uv/) in system `PATH` or `C:\ProgramData\OrbixDeploy\bin\uv.exe` (automatically manages Python versions per app).
- **For Go apps:** Go toolchain in system `PATH`.
- *(Caddy and `cloudflared` are provisioned automatically with SHA-256 verification).*

---

## Installation

### Linux (Ubuntu / Debian — AMD64 & ARM64)

Install or upgrade the latest stable release via console (downloads from GitHub Releases, verifies `SHA256SUMS.txt`, and preserves `/var/lib/orbix`):

```bash
curl -sSL https://deploy.orbixmx.com/install.sh | sudo sh
```

For prerelease builds (`beta`/`rc`) or a pinned version:

```bash
curl -sSL https://deploy.orbixmx.com/install.sh | sudo sh -s -- --prerelease
curl -sSL https://deploy.orbixmx.com/install.sh | sudo sh -s -- --version v0.4.0-beta.4
```

To build locally from source instead:
```bash
go build -o bin/orbixd ./cmd/orbixd
go build -o bin/orbix ./cmd/orbix
sudo bash installers/linux/install.sh ./bin
```

To uninstall safely without deleting `/var/lib/orbix`:
```bash
sudo bash installers/linux/uninstall.sh
```

### Windows (PowerShell or `winget` — Recommended)

Install or upgrade silently via PowerShell (verifies `SHA256SUMS.txt`, installs/upgrades the `OrbixDeploy` Windows Service, CLI, and Desktop app, and preserves `C:\ProgramData\OrbixDeploy`):

```powershell
irm https://deploy.orbixmx.com/install.ps1 | iex
```

Or via `winget` (once published to `microsoft/winget-pkgs`; see [docs/guides/DISTRIBUTION.md](docs/guides/DISTRIBUTION.md)):

```powershell
winget install OrbixMX.OrbixDeploy
```

To build the Windows installer locally from source (requires Go, Node.js, Wails v2, and Inno Setup 6):
1. Build the installer:
   ```powershell
   .\installers\windows\build-release.ps1 -Version 0.1.0
   ```
2. Run the generated `dist\OrbixDeploy-Setup-0.1.0-windows-amd64.exe` as Administrator.
   - Installs `orbixd.exe`, `orbix.exe`, and `orbix-desktop.exe` to `C:\Program Files\Orbix Deploy`.
   - Registers and starts the automatic **`OrbixDeploy`** Windows Service (auto-restarts on boot and crash recovery).
   - Preserves all data in `C:\ProgramData\OrbixDeploy` across upgrades and uninstalls.

> **Installing `uv` for the Windows Service (PowerShell as Administrator):**
> ```powershell
> [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
> $env:UV_INSTALL_DIR = "C:\ProgramData\OrbixDeploy\bin"
> $env:UV_NO_MODIFY_PATH = "1"
> irm https://astral.sh/uv/install.ps1 | iex
> ```

---

## Quick Start (CLI)

### 1. Initialize and start locally (dev mode)
```bash
go build -o bin/orbixd ./cmd/orbixd
go build -o bin/orbix ./cmd/orbix

./bin/orbix init
./bin/orbix doctor
./bin/orbixd serve
```

### 2. Deploy a Python, Go or Node.js application
```bash
# Register app (GitHub, Azure DevOps Repos, or GitLab)
orbix apps create \
  --name ai-agent \
  --repo https://github.com/org/ai-agent \
  --branch main \
  --runtime auto \
  --strategy blue-green \
  --health-path /health

# Optional: encrypted PAT for private repositories (GitHub / Azure DevOps)
orbix apps git-token set ai-agent --token "YOUR_READ_ONLY_PAT"

# Set plain env vars and AES-256-GCM encrypted secrets
orbix env set ai-agent LOG_LEVEL=info
orbix secrets set ai-agent OPENAI_API_KEY=sk-...

# Trigger immutable release deployment
orbix deploy ai-agent

# Stream real-time redacted logs & inspect live OS metrics
orbix logs ai-agent --follow
orbix metrics ai-agent
```

#### Node.js with npm

Install Node.js and npm on the host and make both available on the service account's PATH. Orbix uses the installed versions. Only deploy trusted projects because npm lifecycle scripts run with that account's permissions.

Select **Node.js (npm)** for a Git repository or local folder. Auto checks for `package.json` in the working directory after Python and Go. To try the [sample](examples/node-agent) from the repository root on the daemon host, run

```bash
orbix runtimes inspect node
orbix apps create --name node-agent --local-path ./examples/node-agent --runtime node
orbix deploy node-agent
```

Orbix runs `npm ci` with a package-lock.json or npm-shrinkwrap.json and `npm install` otherwise, including development dependencies for compilation. An invalid lockfile fails the deployment. Define `scripts.build` for an optional `npm run build` and `scripts.start` for `npm start`. The server must listen on `process.env.PORT` and answer the configured health check (default `/health`). Static builds require a server. App commands override `orbix.yaml` settings (`build.install_command`, `build.build_command`, `run.command`).

### 3. Publish via Public HTTPS Domain

#### Option A — Cloudflare Tunnel (zero open ports)
```bash
orbix tunnel setup --account-id <CF_ACCOUNT_ID> --api-token <SCOPED_CF_TOKEN>
orbix domains add ai-agent agent.yourdomain.com --mode cloudflare_tunnel
```

#### Option B — GoDaddy DNS / Direct HTTPS (Caddy Let's Encrypt `:80/:443`)
```bash
# With optional GoDaddy Production API keys (or omit keys for manual A-record mode)
orbix dns godaddy setup --api-key <GD_KEY> --api-secret <GD_SECRET>
orbix domains add ai-agent agent.yourdomain.com --mode direct_https
```

### 4. Continuous Deployment & Rollback
```bash
# Generate encrypted webhook secret & enable auto-deploy
# Supports GitHub (/webhooks/github/{appID}) and Azure DevOps (/webhooks/azure/{appID})
orbix webhook configure ai-agent --auto-deploy --hostname hooks.yourdomain.com

# Instant rollback to previous healthy release
orbix deployments rollback ai-agent

# Online WAL-safe SQLite backup
orbix backup
```

---

## Declarative Configuration (`orbix.yaml`)

Applications can optionally include an `orbix.yaml` manifest in their repository root (validated against [pkg/contracts/orbix.schema.json](pkg/contracts/orbix.schema.json)). Plaintext secrets are forbidden in `orbix.yaml`.

```yaml
version: 1

application:
  name: ai-agent

source:
  branch: main

runtime:
  type: python
  version: "3.12"

build:
  commands:
    - uv sync --frozen --no-dev

run:
  command: "uvicorn main:app --host 127.0.0.1 --port ${PORT}"

network:
  port: auto

healthcheck:
  path: /health
  interval: 10s
  timeout: 5s
  retries: 3

deployment:
  strategy: blue-green
  autoDeploy: true
  keepReleases: 3
```

---

## Security Highlights

- **Encrypted Secrets at Rest:** All secrets, Git PATs, DNS tokens, and webhook secrets are encrypted per row with **AES-256-GCM** using a 256-bit master key protected via **Windows DPAPI** or Linux `0600` keyfile.
- **No Plaintext Secret Leakage:** Read APIs mask secret values, log streams actively redact registered secrets, and Git credentials are never written to URLs or `.git/config`.
- **Network Isolation:** Admin API (`127.0.0.1:9090`) and Caddy Admin (`127.0.0.1:2019`) strictly reject non-loopback `Host` headers and are never exposed publicly.
- **Trust Model:** Native runtimes provide process/dependency isolation, not container/VM sandboxing; Orbix Deploy MVP targets trusted operators and repositories. See [docs/architecture/SECURITY.md](docs/architecture/SECURITY.md) for the full threat model.

---

## Upcoming Features (Roadmap)

- **Docker / Container Runtime Engine (Next Feature):** Optional container-based deployments (`Dockerfile` auto-detection and image execution) alongside native Python/Go runtimes — keeping Docker completely optional for native workloads.
- **Additional Native Runtimes:** .NET and standalone binary/worker runtimes.
- **Zero-Touch `uv` Provisioning:** Automatic SHA-256-verified `uv` installation alongside Caddy and `cloudflared`.
- **Multi-Server Remote Management:** Manage multiple `orbixd` nodes from a single CLI / Desktop console.

---

## Building & Running Tests

```bash
# Run full Go backend, adapter, SQLite, Caddy, GoDaddy & API integration tests
go vet ./...
go test -count=1 ./...

# Build & test Windows Desktop module + React frontend
cd cmd/orbix-desktop/frontend && npm ci && npm run build
cd .. && go test -count=1 ./...

# Verify reference Go AI agent
cd examples/go-agent && go build .
```

---

## Repository Structure

```text
├── cmd/
│   ├── orbixd/            # Headless daemon & Windows Service entry point
│   ├── orbix/             # Cross-platform Cobra CLI
│   └── orbix-desktop/     # Wails v2 + React 19 thin desktop client (separate Go module)
├── internal/
│   ├── core/              # Pure domain entities, state machines & validation
│   ├── service/           # Application use cases & deployment/network orchestration
│   ├── adapter/           # SQLite, Python/Go runtimes, Win/Linux process mgr, Caddy, Cloudflare, GoDaddy, Git, Secrets, Logs, GPU
│   ├── api/               # Loopback Admin API (/api/v1/*) & isolated Webhook Ingress
│   ├── config/            # Configuration & token bootstrap
│   └── platform/          # Windows Service (SCM) & Unix service helpers
├── pkg/
│   ├── contracts/         # Shared DTOs, OpenAPI 3.1 spec & orbix.yaml JSON Schema
│   └── client/            # Shared Go HTTP/SSE client used by CLI and Desktop
├── migrations/            # Embedded versioned SQLite migrations (goose)
├── installers/            # Windows Inno Setup 6 installer & Linux systemd scripts
├── examples/              # Reference Python & Go AI agent applications
└── docs/                  # PRD, Architecture, Security, ADRs, Operations & Progress
```

---

## Documentation

- **Product & Scope:** [PRD](docs/product/PRD.md) · [MVP Scope](docs/product/MVP_SCOPE.md)
- **Architecture & Security:** [Architecture](docs/architecture/ARCHITECTURE.md) · [Security & Threat Model](docs/architecture/SECURITY.md) · [Data Model](docs/architecture/DATA_MODEL.md) · [Deployment Lifecycle](docs/architecture/DEPLOYMENT_LIFECYCLE.md)
- **Operations & Install Guide:** [OPERATIONS.md](docs/guides/OPERATIONS.md)
- **API & Schema Contracts:** [openapi.yaml](pkg/contracts/openapi.yaml) · [orbix.schema.json](pkg/contracts/orbix.schema.json)
- **Architecture Decision Records:** [docs/adr/](docs/adr/)
- **Planning & Tracking:** [Roadmap](docs/ROADMAP.md) · [Backlog](docs/BACKLOG.md) · [Test Plan](docs/TEST_PLAN.md) · [Progress Log](docs/PROGRESS.md)

---

## License

Released under the [MIT License](LICENSE) © 2026 Orbix MX.
