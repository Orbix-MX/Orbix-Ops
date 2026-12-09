# Deployment Lifecycle & State Machine — Orbix Deploy

## 1. Explicit Deployment State Machine

Deployment state is tracked independently of the application's observed running state.

```mermaid
stateDiagram-v2
    [*] --> queued
    queued --> preparing
    queued --> cancelled

    preparing --> cloning
    preparing --> failed
    preparing --> cancelled

    cloning --> installing
    cloning --> failed
    cloning --> cancelled

    installing --> building
    installing --> starting : no build step
    installing --> failed
    installing --> cancelled

    building --> starting
    building --> failed
    building --> cancelled

    starting --> checking_health
    starting --> failed
    starting --> cancelled

    checking_health --> promoting
    checking_health --> failed
    checking_health --> cancelled

    promoting --> succeeded
    promoting --> rolling_back : proxy/promote error

    rolling_back --> rolled_back
    rolling_back --> failed

    succeeded --> [*]
    failed --> [*]
    cancelled --> [*]
    rolled_back --> [*]
```

## 2. Deployment Strategies

### Strategy A: `blue-green` (Default for stateless HTTP APIs & Agents)
1. Acquire per-application deployment lock (reject or queue concurrent deploys for the same app).
2. Clone/fetch exact commit SHA into immutable release directory: `<data_dir>/releases/<app_id>/<deployment_id>/`.
3. Runtime Engine detects/validates runtime, creates isolated environment (`uv venv` / `go build`), builds artifact, and emits `LaunchSpec`.
4. Port Allocator reserves an unused loopback port (avoiding active ports and OS-bound sockets).
5. Process Manager starts candidate process on the candidate port with injected `PORT` + decrypted secrets + env vars.
6. Health Checker polls candidate `http://127.0.0.1:<candidate_port><health_path>` until healthy (or times out).
7. Reverse Proxy Manager atomically updates Caddy upstream for the app's hostnames to `<candidate_port>`.
8. Mark `applications.active_deployment_id = <deployment_id>`, transition deployment to `succeeded`.
9. Gracefully stop the previous release process (after short drain window) and prune releases older than `keep_releases`.

### Strategy B: `recreate` (For GPU / Exclusive-Lock / Single-Instance AI Workloads)
1. Prepare, clone, install dependencies, and build the new release *while the old release is still serving* (minimizing downtime).
2. Gracefully stop the currently active release to free GPU VRAM / fixed port / local file locks.
3. Start the new release and run health checks.
4. If health checks pass → update Caddy upstream (if port changed) and mark `succeeded`.
5. If health checks fail → automatically attempt recovery by restarting the previous `active_deployment_id` release (`rolling_back` → `rolled_back` / `failed`).

## 3. Failure, Cancellation & Rollback Guarantees
- **Concurrency control**: At most one active deployment executes per application at any time.
- **Idempotency**: Duplicate webhook `delivery_id` or repeated triggers for identical commit (when configured) do not spawn conflicting deployments.
- **Proxy safety**: Caddy configuration snapshots are validated before applying; if applying fails, the prior known-good route map is restored immediately.
- **Manual Rollback**: `orbix deployments rollback <app> [--deployment <id>]` creates a new rollback deployment pointing to an existing retained immutable release directory, skipping clone/build, validating health checks, and switching proxy traffic safely.
