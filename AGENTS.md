# AGENTS.md — Orbix Deploy Engineering Guidelines

This file defines permanent architectural and engineering rules for any AI agent or developer working on **Orbix Deploy**.

## 1. Mission & Non-Negotiables
- Build **Orbix Deploy**, a self-hosted, cross-platform (Windows 10/11, Windows Server 2022, Ubuntu/Debian Linux; AMD64 with ARM64 readiness) PaaS specialized in native applications and AI services (Python, Go, MCP servers, persistent workers, GPU workloads) without requiring Docker.
- **No fake completions**: Never treat mocks, stubs, or simulated responses as finished production features. Every phase must be validated with real builds, real processes, and real tests.
- **Keep the repo compilable and tested**: Run `go test ./...` after every meaningful change.

## 2. Architecture Boundaries
- **Modular Monolith** with pragmatic hexagonal boundaries in Go:
  - `internal/core/`: domain entities, value objects, state machines, domain errors. Must NOT import SQLite, HTTP frameworks, Cobra, Wails, OS-specific syscalls, Git, Caddy, or Cloudflare.
  - `internal/service/`: application use cases and orchestration. Depends only on `internal/core` and narrow interfaces defined at the consumer boundary.
  - `internal/adapter/`: concrete implementations (`storage/sqlite`, `runtime/python`, `runtime/golang`, `process/windows`, `process/linux`, `proxy/caddy`, `dns/cloudflare`, `tunnel/cloudflared`, `git`, `secrets`).
  - `internal/api/`: Admin HTTP API (versioned `/api/v1/*`) and isolated public Webhook Ingress listener.
  - `pkg/contracts/` and `pkg/client/`: shared DTOs and Go HTTP client used identically by `orbix` CLI and `orbix-desktop`.
- **Three independent binaries**:
  - `cmd/orbixd`: headless daemon (Windows Service / systemd). Owns all state and lifecycle.
  - `cmd/orbix`: Cobra CLI client. Supports `--json`, `--verbose`, `--non-interactive`, consistent exit codes.
  - `cmd/orbix-desktop`: Wails v2 + React client. Never embeds the deployment engine. Closing it never stops managed apps.

## 3. Hard Technical Decisions (See `docs/adr/`)
- **SQLite**: Pure-Go `modernc.org/sqlite` (zero CGO) + embedded `goose` migrations + `sqlc` typed queries. Always enable `PRAGMA foreign_keys = ON` and `PRAGMA journal_mode = WAL`.
- **Runtime vs. Process Manager**: Runtimes prepare environments, build artifacts, and return a `LaunchSpec`. Only the Process Manager owns PIDs, Win32 Job Objects / Linux PGIDs, graceful shutdown, restart backoff, and stdout/stderr capture.
- **Network Isolation**: Admin API listens on loopback (`127.0.0.1`) with mandatory Bearer token authentication and strict Host validation. Public webhooks listen on a separate loopback port and are the only daemon endpoint exposed via Caddy/Cloudflare Tunnel.
- **Secrets**: Never store plaintext secrets in SQLite, Git URLs, logs, `orbix.yaml`, or API read responses. Encrypt at rest (AES-256-GCM; DPAPI on Windows, `0600` master key on Linux) and redact in log pipelines.
- **No Destructive Changes**: Never delete user data during uninstall or migrations without explicit confirmation.

## 4. Coding & Testing Standards
- Use `log/slog` for structured logging.
- Prefer explicit dependency injection via constructors; no global mutable state.
- Always propagate `context.Context` for cancellation and timeouts.
- Write unit tests for domain rules/state machines and real integration tests (real SQLite temp DB, real HTTP test servers, real OS processes) for adapters and APIs.
- Keep documentation in `docs/` and `docs/PROGRESS.md` synchronized as slices complete.

## 5. Release & Changelog Policy
- **Detailed Changelog Required**: Every release MUST have a clear, detailed section in `CHANGELOG.md` (`## [vX.Y.Z] - YYYY-MM-DD`) explaining all user-facing and technical changes clearly (grouped by Added / Changed / Fixed / Security / Docs as applicable, noting impact on `orbixd`, `orbix` CLI, `orbix-desktop`, and SQLite migrations).
- **Mandatory User Approval Before Publishing**: Whenever an AI agent prepares or publishes a release, it MUST first present the exact target version tag and the complete changelog / release notes to the user and wait for explicit approval BEFORE committing release changes, creating or pushing git tags, or publishing/editing any GitHub Release.
- Never publish a release using only raw commit titles when detailed changelog notes should be provided.

