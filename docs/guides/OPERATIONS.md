# Operations, Installation & Acceptance Runbook — Orbix Deploy

## 1. Installing on Windows (Windows 10/11 & Windows Server 2022)

### Option A — Windows Installer (Inno Setup)
1. Build binaries and installer via PowerShell:
   ```powershell
   .\installers\windows\build-release.ps1 -Version 0.1.0
   ```
2. Run `dist\OrbixDeploy-Setup-0.1.0-windows-amd64.exe` as Administrator.
   - Installs `orbixd.exe`, `orbix.exe`, and `orbix-desktop.exe`.
   - Sets `ORBIX_DATA_DIR=C:\ProgramData\OrbixDeploy`.
   - Registers and starts the automatic Windows Service `OrbixDeploy`.
   - Uninstalling stops & removes the service while **preserving `C:\ProgramData\OrbixDeploy`**.

### Option B — Manual Windows Service Registration
Run PowerShell **as Administrator**:
```powershell
.\bin\orbixd.exe service install --data-dir C:\ProgramData\OrbixDeploy
.\bin\orbixd.exe service start
.\bin\orbixd.exe service status
```

---

## 2. Installing on Linux (Ubuntu / Debian — AMD64 & ARM64)

```bash
# Build or download binaries into ./bin/
go build -o bin/orbixd ./cmd/orbixd
go build -o bin/orbix ./cmd/orbix

# Install system user 'orbix', /var/lib/orbix, binaries, and systemd service
sudo bash installers/linux/install.sh ./bin

# Verify service & daemon health
systemctl status orbixd
sudo -u orbix ORBIX_DATA_DIR=/var/lib/orbix orbix status
```

To uninstall safely without deleting persistent data:
```bash
sudo bash installers/linux/uninstall.sh
# Only add --purge if you explicitly intend to delete /var/lib/orbix
```

---

## 3. End-to-End Public HTTPS Publishing & GitHub CI/CD Walkthrough

1. **Create a scoped Cloudflare API Token** (never use Global API Key):
   - Permissions: `Account → Cloudflare Tunnel → Edit` and `Zone → DNS → Edit` (scoped to your target zone).
2. **Connect Orbix Deploy to Cloudflare Tunnel**:
   ```bash
   orbix tunnel setup --account-id <CF_ACCOUNT_ID> --api-token <SCOPED_TOKEN> --name orbix-prod
   orbix tunnel status
   ```
3. **Register & Deploy a real Python or Go AI Agent**:
   ```bash
   orbix apps create --name ai-agent --repo https://github.com/<org>/<repo> --runtime auto --branch main
   orbix env set ai-agent AI_BASE_URL=http://127.0.0.1:11434/v1
   orbix env set ai-agent AI_MODEL=llama3.2
   orbix secrets set ai-agent AGENT_API_KEY=<strong-api-key>
   orbix deploy ai-agent
   ```
4. **Publish under your public HTTPS domain**:
   ```bash
   orbix domains add ai-agent agent.yourdomain.com
   curl https://agent.yourdomain.com/health
   curl -X POST https://agent.yourdomain.com/agent/chat \
     -H "Authorization: Bearer <strong-api-key>" \
     -H "Content-Type: application/json" \
     -d '{"message":"Hello from Orbix Deploy"}'
   ```
5. **Enable GitHub Push-to-Deploy Webhook**:
   ```bash
   orbix webhook configure ai-agent --hostname hooks.yourdomain.com
   # Copy the printed HMAC secret & URL https://hooks.yourdomain.com/webhooks/github/<app_id>
   # into GitHub Repository Settings -> Webhooks (Content type: application/json, Event: Just the push event).
   ```
   **Monorepos** (several Orbix apps from one repository): create one GitHub webhook per app and
   restrict each app to the paths it owns, so a push only redeploys the apps it touches:
   ```bash
   orbix webhook paths my-api 'apps/api/**' pnpm-lock.yaml
   orbix webhook paths my-web 'apps/web/**' pnpm-lock.yaml
   orbix webhook paths my-api --clear   # back to "deploy on every push"
   ```
   The filter applies to GitHub pushes only and changing it does not rotate the secret. Pushes whose
   changed-file list may be incomplete (new branch, force-push with no commits, 20+ commits) always
   deploy (fail-open). Azure DevOps pushes are not path-filtered. Patterns: `dir/**` (recursive),
   `file.json`, `dir/*.ts` (`*` does not cross `/`); `**` is only valid as a trailing `/**`.
6. **Verify Rollback & Live Observability**:
   ```bash
   orbix logs ai-agent --follow
   orbix metrics ai-agent
   orbix deployments list ai-agent
   orbix deployments rollback ai-agent
   ```

---

## 4. Backup & Disaster Recovery

### Online WAL-Safe Database Backup
While `orbixd` is running, create an atomic snapshot via SQLite `VACUUM INTO`:
```bash
orbix backup --output /safe/backup/orbix-2026-12-09.db
```

### Backing Up Secret Encryption Keys
Secrets inside `orbix.db` are encrypted with AES-256-GCM:
- **Linux**: Back up `/var/lib/orbix/master.key` alongside the database backup in an encrypted vault (without `master.key`, encrypted secrets cannot be decrypted on another host).
- **Windows**: `master.key.dpapi` is bound via Windows DPAPI to the local machine/service context. On a new Windows machine, re-enter secrets via `orbix secrets set` after restoring `orbix.db`.

### Restoring
1. Stop `orbixd` (`orbixd service stop` or `sudo systemctl stop orbixd`).
2. Replace `orbix.db` (and remove stale `orbix.db-wal` / `orbix.db-shm`).
3. Start `orbixd` (`RecoverOnBoot` reconciles desired state automatically).

---

## 5. Self-Update Service (`orbixd`, `orbix`, `orbix-desktop`)

Orbix Deploy checks GitHub Releases (`Orbix-MX/Orbix-Ops`) generated by `.github/workflows/release.yml` and validates every downloaded `.zip` / `.tar.gz` archive against `SHA256SUMS.txt` before extracting or replacing binaries.

- **Default mode**: `manual` (periodic background checks every 6 hours + update notices in `orbix status` and `orbix-desktop`).
- **Apply strategy (hybrid)**:
  - **Writable install directory** (Windows Service `LocalSystem` or user-writable folder): validates staged binaries, replaces them transactionally with `.orbix-bak` backup & rollback, and restarts the service cleanly.
  - **Protected install directory** (Linux `systemd` with `ProtectSystem=strict`): downloads, verifies SHA-256, and stages binaries under `/var/lib/orbix/updates/staged/<version>/`, returning the exact `sudo bash .../install.sh` command to complete the upgrade.

### CLI Commands
```bash
# Inspect current version, policy, and detected release
orbix update status

# Force an immediate check against GitHub Releases
orbix update check

# Download, verify SHA-256, and apply the latest release
orbix update apply --yes

# Configure policy (mode: manual | auto | disabled; channel: stable | prerelease)
orbix update config --mode manual --channel stable --interval 6h

# Optional GitHub token (stored encrypted at rest; not required for public repos)
orbix update config --token <GITHUB_TOKEN>
orbix update config --clear-token

# Update the local CLI binary directly if orbixd is not running
orbix update apply --standalone --yes
```

---

## 6. Letting AI Agents Read Logs (MCP)

The MCP listener is off by default, read-only and bound to loopback. Read the residual risk in `docs/architecture/SECURITY.md` before enabling it.

```bash
# 1. Enable the listener, then restart orbixd
orbix mcp configure --enable

# 2. Allow agents to read the logs of one application
orbix apps agent-logs enable my-app

# 3. Create a token (shown once)
orbix agents tokens create --name claude-local --apps my-app --expires 90d
```

Connect a client to `http://127.0.0.1:9093/mcp` with the header `Authorization: Bearer <token>`. For Claude Code, keep the token in the `ORBIX_AGENT_TOKEN` environment variable and reference it from `.mcp.json`:

```json
{
  "mcpServers": {
    "orbix": {
      "type": "http",
      "url": "http://127.0.0.1:9093/mcp",
      "headers": { "Authorization": "Bearer ${ORBIX_AGENT_TOKEN}" }
    }
  }
}
```

```bash
orbix agents sessions list          # connected agents and activity of the last 24 hours
orbix apps agent-logs disable my-app
orbix agents tokens revoke <id>     # disconnecting a session does not block its token; this does
```
