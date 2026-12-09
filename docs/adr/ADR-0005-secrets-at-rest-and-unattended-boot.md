# ADR-0005: Secrets Encryption at Rest with Unattended OS Reboot Recovery

- **Status**: Accepted
- **Date**: 2026-12-09

## Context
`orbixd` must store sensitive credentials (Cloudflare API token, GitHub PATs, webhook HMAC secrets, app secret env vars) without saving plaintext in SQLite, while still starting unattended after an OS reboot.

## Problem
Envelope encryption requires a Key Encryption Key (KEK) available to the headless daemon on boot without human password entry.

## Alternatives Considered
- **Interactive passphrase on daemon startup**: Incompatible with automatic recovery after reboot.
- **OS Keyring (`Credential Manager` / `libsecret`)**: Unreliable in headless Windows Services and headless Linux `systemd` without desktop session buses.
- **AES-256-GCM in SQLite + OS-scoped KEK protection**:
  - Windows: DPAPI (`CryptProtectData`) scoped to machine/service context.
  - Linux: 32-byte keyfile at `/var/lib/orbix/master.key` (`0600`, owned by `orbix` user), extensible to `systemd-creds`.

## Decision
Encrypt all secrets in SQLite using **AES-256-GCM** with per-record random nonces and key versioning; protect the KEK using **DPAPI on Windows** and a **`0600` service-owned keyfile on Linux**. Pair with active secret redaction in the log pipeline and masked-only API responses.

## Justification
Balances real protection of SQLite files/backups with guaranteed unattended boot reliability across Windows Service and headless Linux servers.

## Consequences
- Positive: Zero plaintext secrets in SQLite, logs, or API reads; zero friction on reboot.
- Negative: Host compromise at `SYSTEM`/`root` level still exposes secrets (explicitly documented in `SECURITY.md`).
