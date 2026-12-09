# ADR-0001: Modular Monolith in Go with Pure-Go SQLite (`modernc.org/sqlite`)

- **Status**: Accepted
- **Date**: 2026-12-09

## Context
Orbix Deploy must run as a lightweight, self-hosted daemon (`orbixd`) on Windows 10/11, Windows Server 2022, and Ubuntu/Debian Linux (AMD64 with ARM64 readiness), with low idle footprint and reliable local persistence.

## Problem
1. Choosing between microservices vs. modular monolith for the control plane.
2. Choosing a SQLite driver in Go (`mattn/go-sqlite3` with CGO vs. `modernc.org/sqlite` pure Go) alongside typed queries (`sqlc`) and migrations.

## Alternatives Considered
- **Microservices**: High operational overhead, IPC complexity, and memory footprint for a single-host self-hosted PaaS.
- **`mattn/go-sqlite3` (CGO)**: Fast, widely used, but requires GCC/MinGW on Windows and breaks straightforward cross-compilation and CI builds.
- **`modernc.org/sqlite` (Pure Go)**: Zero CGO dependency, compiles cleanly on Windows/Linux AMD64/ARM64, supports WAL, foreign keys, and `sqlc`.

## Decision
Build `orbixd` as a **modular monolith** with pragmatic hexagonal Go packages (`internal/core`, `internal/service`, `internal/adapter`, `internal/api`), using **`modernc.org/sqlite`** + embedded **`goose`** migrations + **`sqlc`** typed queries.

## Justification
Eliminating CGO removes the #1 friction point for cross-platform Windows/Linux builds and CI pipelines while keeping full SQLite durability (WAL + foreign keys + transactions). A modular monolith keeps deployments, state reconciliation, and process supervision atomic and simple.

## Consequences
- Positive: Fast reproducible builds on Windows and Linux without C compilers; simple single-binary distribution for `orbixd`.
- Negative: Slightly slower raw query throughput than CGO SQLite (irrelevant for local PaaS control-plane workloads; bulk logs live in rotating files, not SQLite).
