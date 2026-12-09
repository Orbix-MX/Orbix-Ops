# Orbix Deploy

**Orbix Deploy** is a lightweight, self-hosted, cross-platform PaaS for deploying, supervising, monitoring, and publicly exposing native applications and AI services (Python APIs, Go services, AI agents, MCP servers, persistent workers, and GPU workloads) — **without requiring Docker**.

## Three Independent Binaries

- **`orbixd`** — Headless daemon (Windows Service / Linux `systemd`) owning SQLite state, deployments (`blue-green` & `recreate`), runtimes (Python/`uv`, Go), native process trees (Win32 Job Objects / Linux PGID), rotating logs + SSE redaction, Caddy reverse proxy, Cloudflare DNS/Tunnel, and an isolated GitHub Webhook Ingress.
- **`orbix`** — Cross-platform Cobra CLI sharing `pkg/client` (`--json`, `--non-interactive`, consistent exit codes).
- **`orbix-desktop`** — Windows desktop GUI (Wails v2 + React 19 + TypeScript + Tailwind CSS) acting purely as a client of `orbixd`. Closing the UI never stops deployed applications.

## Supported Platforms

- **Windows**: Windows 10/11, Windows Server 2022 (`amd64`, `arm64`-ready)
- **Linux**: Ubuntu, Debian (`amd64`, `arm64`)

## Quick Start

### Local Development
```bash
# Build daemon and CLI
go build -o bin/orbixd ./cmd/orbixd
go build -o bin/orbix ./cmd/orbix

# Initialize local config and 256-bit Admin API token
./bin/orbix init
./bin/orbix doctor

# Start daemon in foreground
./bin/orbixd serve

# Deploy a Python or Go AI agent
./bin/orbix apps create --name ai-agent --repo https://github.com/org/ai-agent --runtime auto --branch main
./bin/orbix secrets set ai-agent AGENT_API_KEY=your-secret-key
./bin/orbix deploy ai-agent
./bin/orbix logs ai-agent --follow
```

### Production Installation
- **Windows**: Run `.\installers\windows\build-release.ps1` or install as Windows Service via `orbixd.exe service install` + `orbixd.exe service start`.
- **Linux (Ubuntu/Debian)**: Run `sudo bash installers/linux/install.sh ./bin` to install user `orbix`, `/var/lib/orbix`, and `orbixd.service` (`systemd`).
- Full operational guide (Cloudflare Tunnel, GitHub Webhooks, Backups & Restore): [docs/guides/OPERATIONS.md](docs/guides/OPERATIONS.md).

## Running Tests

```bash
go test -count=1 ./...
cd cmd/orbix-desktop && go test ./...
cd examples/go-agent && go build .
```

## Documentation

- Product & MVP Scope: [docs/product/PRD.md](docs/product/PRD.md) | [docs/product/MVP_SCOPE.md](docs/product/MVP_SCOPE.md)
- Architecture & Security: [docs/architecture/ARCHITECTURE.md](docs/architecture/ARCHITECTURE.md) | [docs/architecture/SECURITY.md](docs/architecture/SECURITY.md)
- Data Model & Lifecycle: [docs/architecture/DATA_MODEL.md](docs/architecture/DATA_MODEL.md) | [docs/architecture/DEPLOYMENT_LIFECYCLE.md](docs/architecture/DEPLOYMENT_LIFECYCLE.md)
- Operations & Install Guide: [docs/guides/OPERATIONS.md](docs/guides/OPERATIONS.md)
- ADRs: [docs/adr/](docs/adr/)
- Roadmap, Backlog, Test Plan & Progress: [docs/ROADMAP.md](docs/ROADMAP.md) | [docs/BACKLOG.md](docs/BACKLOG.md) | [docs/TEST_PLAN.md](docs/TEST_PLAN.md) | [docs/PROGRESS.md](docs/PROGRESS.md)
