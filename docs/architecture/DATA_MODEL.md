# Data Model — Orbix Deploy

SQLite (`modernc.org/sqlite`) is the local source of truth for desired configuration, deployment history, audit logs, and metadata. Application stdout/stderr payloads are **not** stored in SQLite (stored in rotating files with metadata pointers).

## 1. SQLite Pragmas & Durability
Every connection enables:
- `PRAGMA foreign_keys = ON;`
- `PRAGMA journal_mode = WAL;`
- `PRAGMA synchronous = NORMAL;`
- `PRAGMA busy_timeout = 5000;`

Migrations are embedded via `goose` and executed atomically on daemon startup.

## 2. Entity Relationship Overview

```mermaid
erDiagram
    applications ||--o{ application_env_vars : has
    applications ||--o{ application_domains : binds
    applications ||--o{ deployments : tracks
    applications ||--o{ process_instances : runs
    applications ||--o{ webhook_events : receives
    deployments ||--o{ deployment_jobs : schedules
    deployments ||--o| process_instances : spawns

    applications {
        TEXT id PK
        TEXT name UK
        TEXT description
        TEXT repo_url
        TEXT branch
        TEXT runtime_type
        TEXT runtime_version
        TEXT working_dir
        TEXT install_cmd
        TEXT build_cmd
        TEXT start_cmd
        TEXT deploy_strategy
        INTEGER desired_port
        TEXT health_check_path
        INTEGER health_check_interval_sec
        INTEGER health_check_timeout_sec
        INTEGER health_check_retries
        TEXT restart_policy
        TEXT desired_state
        TEXT active_deployment_id FK
        TEXT git_credential_id FK
        INTEGER auto_deploy
        INTEGER keep_releases
        TEXT created_at
        TEXT updated_at
    }

    deployments {
        TEXT id PK
        TEXT app_id FK
        INTEGER sequence_num
        TEXT commit_sha
        TEXT commit_message
        TEXT trigger_type
        TEXT status
        TEXT release_dir
        INTEGER assigned_port
        TEXT error_message
        TEXT log_path
        TEXT started_at
        TEXT finished_at
        TEXT created_at
    }

    process_instances {
        TEXT id PK
        TEXT app_id FK
        TEXT deployment_id FK
        INTEGER pid
        INTEGER port
        TEXT status
        INTEGER restart_count
        TEXT started_at
        TEXT stopped_at
        TEXT last_health_status
        TEXT last_health_checked_at
    }

    application_env_vars {
        TEXT id PK
        TEXT app_id FK
        TEXT key
        TEXT value_plain
        BLOB value_ciphertext
        BLOB value_nonce
        INTEGER is_secret
        INTEGER key_version
        TEXT updated_at
    }

    application_domains {
        TEXT id PK
        TEXT app_id FK
        TEXT hostname UK
        TEXT cloudflare_zone_id
        TEXT cloudflare_record_id
        TEXT tunnel_route_status
        INTEGER tls_verified
        TEXT created_at
    }
```

## 3. Core Tables & Phase Rollout

| Table | Phase | Responsibility |
| :--- | :---: | :--- |
| `system_settings` | 1 | Key-value daemon configuration (ports, tunnel ID, retention defaults, schema metadata). |
| `applications` | 1 | Desired configuration for each managed application (name, repo, branch, runtime, commands, health checks, deploy strategy, desired state). |
| `deployments` | 1 | Versioned immutable release records with explicit deployment state machine status. |
| `audit_events` | 1 | Append-only administrative & security audit log. |
| `application_env_vars` | 2 | Non-secret env vars (`value_plain`) and encrypted secrets (`value_ciphertext`, `value_nonce`, `is_secret = 1`). |
| `secrets` | 2 | System-level encrypted credentials (Cloudflare API token, GitHub PATs, per-app webhook secrets). |
| `process_instances` | 2 | Observed process runtime metadata (PID, port, restarts, health check observations). |
| `runtime_installations` | 2 | Cached/managed runtime & tool versions (`uv`, Python versions, Go toolchains, `caddy`, `cloudflared`). |
| `application_domains` | 3 | Custom domains/subdomains mapped to apps, including Orbix-owned Cloudflare DNS record IDs. |
| `deployment_jobs` | 4 | Persistent durable job queue for async/webhook deployments and crash recovery. |
| `webhook_events` | 4 | Received GitHub deliveries (`delivery_id` unique) for replay protection and diagnostics. |

## 4. State Reconciliation Rule
`orbixd` **never** assumes a persisted `process_instances.status = 'running'` row reflects live OS reality after a crash or reboot:
1. On boot, `orbixd` inspects persisted `Running` process records against live OS PIDs/start-times.
2. Dead processes are marked `stopped`/`orphaned`; apps with `desired_state = 'running'` and an `active_deployment_id` are automatically restarted via the Process Manager and re-registered in Caddy.
3. Interrupted in-flight deployments (`preparing`, `cloning`, `installing`, `building`, `starting`, `checking_health`, `promoting`) are transitioned to `failed` with reason `daemon_restarted` and their partial release directories cleaned up.
