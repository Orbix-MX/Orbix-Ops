# MVP Scope & Acceptance Criteria — Orbix Deploy

## 1. End-to-End MVP Goal
The MVP is complete **only** when a user can execute the full lifecycle in a real environment (no mocks):
1. Install `orbixd` and `orbix` (plus `orbix-desktop` on Windows).
2. Connect a public or private GitHub repository containing a real Python or Go AI Agent.
3. Auto-detect runtime (`python` via `uv` or `go` via Go toolchain), configure env vars, secrets, and commands.
4. Deploy as a persistent supervised service on an automatically assigned internal port.
5. Attach a custom domain/subdomain and publish over HTTPS via Cloudflare Tunnel + Caddy.
6. Verify live access from the public internet (including real AI provider chat completion).
7. Stream real-time logs (with secrets redacted) and inspect host/process resource metrics.
8. Configure a GitHub webhook, push a commit, and verify automated release build, health check validation, and promotion.
9. Verify automatic preservation of the previous version on failed build/health check, and manual rollback to a prior release.

## 2. In Scope (MVP)
- **Runtimes**: Python (`uv`) and Go (`go` toolchain).
- **Platforms**: Windows 10/11, Windows Server 2022, Ubuntu/Debian Linux (AMD64; ARM64-compatible code/builds).
- **Infrastructure Integration**: Managed `caddy`, `cloudflared`, and `uv` binaries (version-pinned, SHA256-verified); Cloudflare DNS & Tunnel API; GitHub repos (PAT) & webhooks.
- **Deployment Strategies**: `blue-green` (default for stateless HTTP services) and `recreate` (for GPU/exclusive-state workloads).
- **Clients**: `orbix` CLI (100% feature parity) and `orbix-desktop` Windows app (Wails v2 + React) consuming the exact same `/api/v1` API.
- **Declarative Config**: Optional `orbix.yaml` with JSON Schema validation (introduced in Phase 4/5; admin/UI config overrides YAML; zero plaintext secrets).
- **Reference Apps**: Real Python (FastAPI) and Go (`net/http`) AI Agents using OpenAI-compatible API (`AI_BASE_URL`, `AI_API_KEY`, `AI_MODEL` — works with Ollama or hosted LLMs).
- **Optional Metrics**: NVML GPU telemetry as a graceful optional adapter (no-op when absent).

## 3. Explicit Exclusions (Out of MVP)
- Kubernetes, clustering, multi-node orchestration, or remote multi-server management.
- Multi-tenancy, billing, marketplace, or enterprise RBAC.
- Docker/container runtime execution (extensible interface only).
- Managed databases, autoscaling, service mesh.
- Custom HTTP reverse proxy or custom Git implementation.
- Linux TUI (Bubble Tea deferred post-MVP).

## 4. Verifiable Acceptance Criteria

| ID | Criterion | Verification Method |
| :--- | :--- | :--- |
| **AC-01** | `orbixd` starts automatically after OS reboot on Windows and Linux and restores active apps, Caddy routes, and Cloudflare Tunnel. | E2E reboot test on Windows + Ubuntu/Debian. |
| **AC-02** | Python AI Agent deploys from public & private GitHub repos, binds auto-assigned port, passes `/health`, and responds to `POST /agent/chat` over public `https://<domain>`. | Real deployment + external HTTPS request with real LLM backend. |
| **AC-03** | Go AI Agent compiles from `go.mod`, runs as a supervised binary, and responds over public `https://<domain>`. | Real deployment + external HTTPS request. |
| **AC-04** | Valid GitHub push webhook triggers a new immutable release; healthy release promotes atomically in Caddy. | Real GitHub push + webhook delivery audit + version endpoint check. |
| **AC-05** | Failed build or failed health check leaves the previous active version serving traffic and marks deployment `Failed`. | Automated E2E failure injection test. |
| **AC-06** | `orbix deployments rollback` (and Desktop UI rollback) restores the previous release and switches proxy traffic back. | Automated E2E rollback test. |
| **AC-07** | Invalid webhook HMAC signatures and duplicate delivery IDs are rejected without creating deployments. | Integration + E2E webhook security tests. |
| **AC-08** | Live logs stream via SSE in CLI (`--follow`) and Desktop UI with secret values redacted; logs rotate within configured size limits. | Integration test + live inspection. |
| **AC-09** | Admin API rejects unauthenticated requests, rejects invalid `Host` headers, and is unreachable via the public Cloudflare Tunnel. | Security integration tests. |
| **AC-10** | Secrets are encrypted at rest in SQLite (no plaintext matches on DB file scan) and never returned in full via API read endpoints. | Automated DB binary scan + API contract tests. |
| **AC-11** | Closing `orbix-desktop` on Windows does not stop running applications, Caddy, or `cloudflared`. | Windows E2E desktop test. |
