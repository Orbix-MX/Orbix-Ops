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
