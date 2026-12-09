# ADR-0003: Authenticated Loopback Admin API & Isolated Webhook Ingress

- **Status**: Accepted
- **Date**: 2026-12-09

## Context
`orbixd` must communicate cleanly with both `orbix` CLI and `orbix-desktop` (Wails v2) on Windows and Linux, while also receiving public GitHub webhooks over HTTPS.

## Problem
1. Choosing the local IPC transport for the MVP without prematurely hitting cross-platform ACL friction (Windows Named Pipes across Service/Interactive sessions) while keeping security high.
2. Preventing public exposure of administrative RCE capabilities when exposing the GitHub webhook endpoint.

## Alternatives Considered
- **Unix Domain Sockets (Linux) + Named Pipes (Windows) from Day 1**: Eliminates TCP loopback port, but adds significant early Windows DACL/Service-vs-User complexity.
- **Single HTTP listener for both Admin API and Webhooks**: High blast radius; a Caddy misconfiguration could expose the Admin API to the internet.
- **Two isolated HTTP loopback listeners + Bearer Auth + Transport Abstraction**:
  - Admin API on `127.0.0.1:9090` (Bearer token + Host allowlist; never routed by Caddy).
  - Webhook Ingress on `127.0.0.1:9091` (only `/webhooks/github`, HMAC-SHA256 verified, deduplicated; routable via Caddy/Tunnel).

## Decision
Implement **two strictly separated HTTP listeners** on loopback, using a shared Go `pkg/client` over `http.RoundTripper` so Unix Domain Sockets / Named Pipes can be plugged in later without changing API contracts.

## Justification
Eliminates cross-platform IPC blockers in Phase 1 while defending against DNS rebinding, unauthenticated local access, and accidental internet exposure of admin endpoints.

## Consequences
- Positive: Identical protocol across Windows/Linux, trivial SSE streaming, hard network boundary between admin plane and webhook plane.
- Negative: Requires safeguarding the local Bearer token file with strict OS permissions (`0600` on Linux; restricted ACL on Windows).
