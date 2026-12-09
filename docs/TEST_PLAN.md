# Test Strategy & Plan — Orbix Deploy

## 1. Guiding Principles
- **Real integrations over mocks**: Database, HTTP API, Git, runtimes, process supervision, and proxy routing must be validated against real binaries and real OS primitives.
- **Layered test pyramid**: Fast deterministic unit tests for domain logic; real-temp-resource integration tests for adapters/API; full real-environment E2E tests for MVP acceptance.
- **Explicit external dependency boundary**: Tests requiring external cloud credentials (Cloudflare API, GitHub remote webhooks, hosted LLM APIs) are gated behind explicit environment variables and documented in CI/manual test runbooks so offline/PR CI remains deterministic.

## 2. Test Layers

### Layer 1 — Unit Tests (`go test ./internal/core/... ./internal/service/...`)
- Application & config validation (names, URLs, ports, path traversal rejection, deploy strategy rules).
- Deployment state machine transitions (all valid edges and rejection of invalid transitions).
- Restart policy & exponential backoff calculations.
- Webhook HMAC signature verification and branch matching logic.
- Secret redactor pattern coverage.

### Layer 2 — Integration Tests (`go test ./internal/adapter/... ./internal/api/... ./tests/integration/...`)
- **SQLite**: Real temp DB with `goose` migrations, WAL & foreign keys enabled, CRUD, uniqueness constraints, audit events, and transaction rollback.
- **Admin API + Shared Client**: Live `httptest.Server` / loopback listener exercising `pkg/client` end-to-end: auth rejection (missing/wrong token), Host header rejection, CRUD lifecycle, structured error codes.
- **Git & Runtimes** (Phase 2/5): Real local bare Git repositories, real `uv` Python venv builds, real `go build` compilation.
- **Process Manager** (Phase 2): Real child processes spawning grandchildren verifying full process-tree termination (Job Objects on Windows, PGID on Linux), graceful shutdown timeout, and restart backoff.
- **Caddy** (Phase 3): Real Caddy loopback instance route creation, upstream switch, and invalid config rollback.

### Layer 3 — End-to-End Acceptance Matrix (Phase 2–7)

| Scenario | Platforms | Automated / Controlled Real |
| :--- | :--- | :--- |
| Python AI Agent deploy + `/health` + `/version` + `/agent/chat` | Windows, Linux | Real (Ollama or OpenAI-compatible) |
| Go AI Agent deploy + `/health` + `/version` + `/agent/chat` | Windows, Linux | Real |
| Failed build / failed health check preserves previous active release | Windows, Linux | Automated E2E |
| Manual rollback restores prior release and proxy route | Windows, Linux | Automated E2E |
| Valid, invalid-HMAC, and duplicate GitHub webhooks | Windows, Linux | Automated + Real GitHub |
| Port conflict & duplicate domain rejection | Windows, Linux | Automated E2E |
| Caddy config failure rollback | Windows, Linux | Automated E2E |
| Secrets encrypted in SQLite binary & redacted in SSE logs | Windows, Linux | Automated E2E |
| Daemon restart & full OS reboot state reconciliation | Windows, Linux | Controlled E2E |
| Closing `orbix-desktop` leaves apps and tunnel running | Windows | Controlled E2E |

## 3. CI Pipeline (GitHub Actions)
- Runs on every push/PR across `windows-latest` and `ubuntu-latest`:
  - `go vet ./...`
  - `go test -race ./...`
  - Cross-platform builds of `orbixd` and `orbix` (`windows/amd64`, `linux/amd64`, `linux/arm64`).
