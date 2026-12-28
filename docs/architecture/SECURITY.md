# Security Architecture & Threat Model — Orbix Deploy

## 1. Security Posture & Trust Boundaries
Orbix Deploy executes user-configured build and start commands natively on the host OS. **Arbitrary code execution by an authorized administrator is an intentional capability**, making the control plane a high-value security boundary.

### Explicit MVP Trust Assumptions
- Single-operator / trusted administrator model.
- Repositories deployed are trusted by the operator.
- **Native isolation limits**: Python virtual environments (`uv`), Go binaries, Win32 Job Objects, and Linux process groups provide **resource/lifecycle isolation**, NOT a security sandbox equivalent to containers or VMs. Untrusted multi-tenant workloads are explicitly out of MVP scope.

## 2. Threat Model & Mitigations

| Threat | Surface | Mitigation |
| :--- | :--- | :--- |
| **Unauthorized local RCE / DNS Rebinding** | Admin API (`127.0.0.1:9090`) | Mandatory high-entropy Bearer token (256-bit random) in `Authorization` header; strict `Host` header allowlist (`127.0.0.1`, `localhost`); token file protected with restrictive OS ACLs (`0600` on Linux; owner/service-only ACL on Windows). |
| **Admin API Exposure via Tunnel** | Cloudflare Tunnel / Caddy | Admin API (`127.0.0.1:9090`) and Caddy Admin API bind strictly to loopback on dedicated ports and are **never** registered as Caddy proxy routes. Public webhooks use an isolated listener (`127.0.0.1:9091`). |
| **VPS Web Console Exposure** | Built-in Web UI (`web.addr`, default `127.0.0.1:9092`, opt-in) | Disabled by default; fail-closed if enabled without a password. Dedicated credentials hashed with PBKDF2-HMAC-SHA256 (600,000 iterations), `HttpOnly` + `SameSite=Strict` (+ `Secure` under HTTPS) session cookies, mandatory `X-Orbix-CSRF` + `Origin` checks on mutations, optional strict `Host` allowlist, per-IP login rate limiting (5 fails / 15m), and strict CSP/HSTS/anti-clickjacking headers. |
| **Forged or Replayed Webhooks** | `POST /webhooks/github` | Mandatory HMAC-SHA256 verification (`X-Hub-Signature-256`) using constant-time comparison against per-app encrypted webhook secret; `X-GitHub-Delivery` deduplication stored in `webhook_events` table. |
| **Secret Leakage in DB / Logs / API** | SQLite, Logs, Git, HTTP API | Secrets encrypted at rest via AES-256-GCM; read APIs return masked metadata only (`is_secret: true`, never plaintext); log pipeline runs an active secret redactor over stdout/stderr and build output; Git uses ephemeral `GIT_ASKPASS` (never tokens in `.git/config` or URLs). |
| **Agent Access to Logs** | Built-in MCP listener (`mcp.addr`, default `127.0.0.1:9093`, opt-in) | Separate read-only listener without `/api/v1` routes; the admin token is rejected. Access needs both the per-app `agent_log_access` flag (off by default) and an agent token that covers the app. Tokens carry a 256-bit secret, are stored as SHA-256 hashes, expire (90 days by default, 1 year at most) and are shown once. Disabling the flag or revoking a token ends open reads. `Host`/`Origin` allowlist; a non-loopback bind without `allowed_hosts` does not start. Per token: 60 calls/min and 2 concurrent `follow_logs`; 256 KiB per response. |
| **Prompt Injection via Logs** | Log text returned to AI agents | Log text only travels in `entries[].message` of a JSON result marked `untrusted_content: true` with a fixed notice. ANSI sequences, control characters and invisible/bidirectional Unicode are removed, then registered secrets and common credential patterns are redacted. See the residual risk in section 5. |
| **Command Injection** | Administrative endpoints & adapters | Never pass untrusted parameters through a shell when invoking internal tools (`git`, `uv`, `go`, `cloudflared`); pass argument slices directly to `exec.CommandContext`. User-defined build/start commands are strictly admin-authenticated. |
| **Path Traversal** | Release dirs, working_dir, logs | Canonicalize paths with `filepath.Clean` + `filepath.Rel` verification ensuring working directories and artifacts stay strictly inside the assigned release root. |
| **Privilege Escalation** | OS Service execution | Run `orbixd` under least-privilege service account (`NT SERVICE\orbixd` on Windows; non-root `orbix` user on Linux), never `root` or unrestricted interactive admin when avoidable. |
| **Privilege Escalation via Nginx Bridge** | `orbix-nginx-reload` helper (root, Linux) | `orbixd` stays non-root with `NoNewPrivileges=true`; it only proposes `<hostname>.conf` files in an `orbix`-owned `sites_dir` and writes an atomic JSON trigger. Nginx never reads `sites_dir`: the helper opens each proposal once (`O_NOFOLLOW`, regular files only), validates those exact bytes and publishes them to root-owned `/etc/nginx/orbix-sites`, the only directory Nginx includes, closing the validate-then-reload TOCTOU window (restoring the previous published set if `nginx -t` or the reload fails). A root `Type=oneshot` unit started by a `systemd .path` runs a fixed Python helper that reads paths and upstream from root-owned `/etc/orbix/nginx-bridge.json` (never from the trigger), validates every hostname/email by regex, enforces a directive allowlist on each vhost (no `include`, `default_server`, catch-all `server_name`, socket options in `listen`, foreign `root`/`proxy_pass`, or certificates outside `allowed_cert_dirs` after `realpath`), runs `nginx -t` before `systemctl reload nginx`, and calls only `certbot certonly --webroot` — all as argument lists, never through a shell. Protocol: `docs/architecture/nginx-bridge-protocol.md`. |
| **Hijacking Existing Nginx Sites** | Host Nginx shared with non-Orbix vhosts | The Orbix include is loaded last so it can never become an implicit default server; the helper rejects hostnames already declared by a vhost outside `sites_dir` (`nginx -T` analysis) and any `conflicting server name` warning; Orbix never edits `/etc/nginx` files other than its own include, and the bootstrap aborts if `nginx -T` shows any change to existing servers. |
| **DNS Hijacking / Destructive Cleanup** | Cloudflare API | Require least-privilege scoped API tokens (Zone DNS Edit + Account Tunnel Edit — never Global API Key). Track Orbix-managed DNS record IDs in SQLite and never delete unmanaged DNS records. |

## 3. Secret Encryption & Unattended Boot
To survive unattended OS reboots without interactive passphrases:
- **Data Encryption**: Each secret row in SQLite stores `ciphertext`, `nonce`, and `key_version` encrypted with AES-256-GCM.
- **Key Encryption Key (KEK) Storage**:
  - **Windows**: Protected via Windows DPAPI (`CryptProtectData`), bound to the machine/service security context.
  - **Linux**: 32-byte random master key stored at `/var/lib/orbix/master.key` with mode `0600` owned exclusively by the `orbix` service user (compatible with future `systemd-creds` integration).
- **Documented Limit**: This architecture protects SQLite backups, file leaks, and accidental disclosure. It cannot defend against an attacker who already holds `SYSTEM`/`root` privileges on the host.

## 4. Audit Logging
Every mutating administrative operation (app create/update/delete, secret set/delete, deploy trigger, rollback, domain attach/remove, webhook config, agent log access, agent token create/revoke, agent session disconnect) writes an append-only `audit_events` record capturing timestamp, actor/source (`cli`, `desktop`, `webhook`, `system`), action, target resource ID, outcome, and sanitized metadata.

Agent reads are audited as `mcp.read` with token, tool, app and entry count, never log content; `follow_logs` reads are grouped per minute.

## 5. AI Agents Reading Logs: Residual Risk
Anyone who can make an application log text (a URL, a User-Agent, a commit message) can try to give orders to the agent that reads it. `orbixd` separates, labels and cleans that text, but **it cannot guarantee that a model ignores it**, and pattern redaction does not recognize every secret an application may print. Therefore:
- Give an agent that reads logs the minimum permissions in its other tools.
- Require human confirmation before it takes actions with side effects.
- Enable `agent_log_access` only on applications whose logs you would share with that agent and its model provider.
