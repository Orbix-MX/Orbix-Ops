# ADR-0004: Strict Boundary Between Runtime Engine and Process Manager

- **Status**: Accepted
- **Date**: 2026-12-09

## Context
Orbix Deploy supports multiple native runtimes (Python/`uv`, Go, and future Node.js/.NET/Docker) across Windows and Linux, with persistent process supervision, graceful shutdown, restart backoff, and process tree cleanup.

## Problem
Mixing OS process lifecycle (`Start`/`Stop`/PID/signals) inside each Runtime implementation duplicates tricky Windows/Linux process tree code and causes orphaned child processes (e.g., `uv run` spawning `uvicorn` workers).

## Alternatives Considered
- **Runtime owns Start/Stop**: Couples Python and Go adapters to Win32 Job Objects and Linux PGIDs.
- **Strict Split (`Runtime` emits `LaunchSpec`; `ProcessManager` owns execution)**: Runtime handles detection, environment preparation, dependency install, build, and launch command resolution. Process Manager handles OS process trees, signals, restart policies, and log capture.

## Decision
Adopt the **strict split**:
- `Runtime` interface: `Detect`, `Validate`, `Prepare`, `InstallDependencies`, `Build`, `ResolveLaunchSpec`, `Cleanup`.
- `ProcessManager` interface: `Start`, `Stop`, `Restart`, `Status`, `Reconcile` — implemented natively with **Win32 Job Objects** (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) on Windows and **Process Groups (`Setpgid`)** on Linux.

## Justification
Guarantees that killing or restarting any app terminates its entire child process tree cleanly regardless of runtime, and allows adding new runtimes (Node.js, Go, binary, MCP) with zero OS process-supervision boilerplate.

## Consequences
- Positive: Clean separation of concerns, high testability, zero orphan leaks on Windows/Linux.
- Negative: Future Docker runtime will require either a container-oriented supervisor adapter or a `ProcessManager` implementation delegating to container lifecycle.
