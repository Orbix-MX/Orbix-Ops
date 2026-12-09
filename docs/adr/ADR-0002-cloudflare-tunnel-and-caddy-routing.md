# ADR-0002: Public Publishing via Cloudflare Tunnel + Caddy Internal Loopback Proxy

- **Status**: Accepted
- **Date**: 2026-12-09

## Context
Orbix Deploy must expose locally deployed native services over HTTPS on custom domains without requiring a static public IP or opening inbound firewall ports, while supporting zero-downtime swaps, WebSockets, and HTTP streaming (SSE for AI agents).

## Problem
How should Cloudflare DNS, `cloudflared`, and Caddy divide responsibilities without causing TLS conflicts, propagation race conditions during promotion, or unintended public exposure?

## Alternatives Considered
1. **`cloudflared` directly to each app port (no Caddy)**: Simplifies topology, but every blue-green port swap requires calling Cloudflare's remote Tunnel API (slow eventual consistency → transient 502s) and loses a local proxy foundation for future non-Cloudflare LAN/direct exposure.
2. **Wildcard DNS (`*.apps.domain.com`) to Caddy**: Convenient, but Cloudflare Universal SSL only covers one subdomain level and wildcard ingress weakens explicit opt-in exposure.
3. **Remotely-managed `cloudflared` with explicit hostnames → Caddy HTTP loopback proxy → App**: Explicit opt-in per hostname, atomic local upstream swaps via Caddy Admin API, and clean separation of edge TLS vs. local routing.

## Decision
Adopt **Alternative 3**:
- Cloudflare terminates HTTPS at the edge and routes explicit Orbix-managed hostnames over a remotely-managed `cloudflared` tunnel to Caddy's internal HTTP loopback listener (e.g., `127.0.0.1:20180`).
- Caddy runs with Automatic HTTPS **disabled** (pure HTTP reverse proxy routing by `Host` header), configured dynamically via Caddy Admin API (`127.0.0.1:2019`, loopback-only).
- Orbix manages explicit CNAME DNS records in Cloudflare using scoped API tokens and tracks their record IDs so unmanaged DNS records are never modified or deleted.
- Managed `caddy`, `cloudflared`, and `uv` binaries are downloaded as version-pinned, SHA256-verified executables inside Orbix's data directory.

## Justification
Provides atomic local blue-green promotion, preserves HTTP streaming/WebSockets for AI workloads, avoids ACME port 80/443 conflicts behind NAT, and ensures strict opt-in domain exposure.

## Consequences
- Positive: Zero-downtime local upstream switches, no inbound ports needed, future-proof for non-Cloudflare direct HTTPS.
- Negative: Requires supervising two local infrastructure daemons (`caddy` and `cloudflared`) alongside user apps.
