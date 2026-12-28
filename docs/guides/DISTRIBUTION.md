# Guía de Distribución (`deploy.orbixmx.com` y `winget`)

Esta guía explica cómo activar y mantener los instaladores por consola de **Orbix Deploy** bajo el dominio `https://deploy.orbixmx.com` (usando Cloudflare Pages) y el paquete oficial de `winget` (`OrbixMX.OrbixDeploy`).

---

## 1. Publicar `deploy.orbixmx.com` en Cloudflare Pages (configuración única)

Los archivos estáticos listos para servir viven en [`installers/web/`](../../installers/web/):

- `install.sh` — bootstrap POSIX `sh` para Linux (AMD64 / ARM64) con verificación SHA-256.
- `install.ps1` — bootstrap PowerShell para Windows (5.1 y 7+) con verificación SHA-256.
- `_headers` — cabeceras `Content-Type: text/plain; charset=utf-8`, caché corta (`max-age=300`) y seguridad básica.
- `index.html` — página rápida de comandos para quien abra `https://deploy.orbixmx.com/` en el navegador.

### Pasos en Cloudflare Dashboard

1. Entra a **Workers & Pages → Create → Pages → Connect to Git**.
2. Selecciona el repositorio público **`Orbix-MX/Orbix-Ops`**.
3. En **Build settings**:
   - **Production branch**: `main`
   - **Framework preset**: `None`
   - **Build command**: *(vacío)*
   - **Build output directory**: `installers/web`
4. Haz clic en **Save and Deploy**.
5. Una vez desplegado, ve a la pestaña **Custom domains → Set up a custom domain** y agrega:
   - `deploy.orbixmx.com`
   - Como el dominio ya está en Cloudflare DNS, Cloudflare creará automáticamente el registro CNAME y el certificado TLS.

### Verificación tras publicar

```powershell
(Invoke-WebRequest -Uri "https://deploy.orbixmx.com/install.sh" -Method Head -UseBasicParsing).StatusCode
```

```powershell
(Invoke-WebRequest -Uri "https://deploy.orbixmx.com/install.ps1" -Method Head -UseBasicParsing).StatusCode
```

Ambos deben devolver `200` con `Content-Type: text/plain; charset=utf-8`.

---

## 2. Comandos de instalación y actualización para usuarios

### Linux (Ubuntu / Debian — AMD64 y ARM64)

Instalar o actualizar a la última versión estable:

```bash
curl -sSL https://deploy.orbixmx.com/install.sh | sudo sh
```

Instalar o actualizar usando el canal `prerelease` (betas/RC):

```bash
curl -sSL https://deploy.orbixmx.com/install.sh | sudo sh -s -- --prerelease
```

Instalar una versión específica o simular sin modificar el servidor (`--dry-run`):

```bash
curl -sSL https://deploy.orbixmx.com/install.sh | sudo sh -s -- --version v0.4.0-beta.4
```

```bash
curl -sSL https://deploy.orbixmx.com/install.sh | sh -s -- --dry-run
```

> El script verifica `SHA256SUMS.txt` antes de extraer y delega al `install.sh` interno del tarball, que detiene `orbixd`, reemplaza `/usr/local/bin/orbix{,d}`, conserva intacto `/var/lib/orbix` y reinicia el servicio `systemd`.

### Windows (PowerShell)

Instalar o actualizar a la última versión estable (ejecuta el instalador Inno Setup en silencio y preserva `C:\ProgramData\OrbixDeploy`):

```powershell
irm https://deploy.orbixmx.com/install.ps1 | iex
```

Canal `prerelease` (beta):

```powershell
$env:ORBIX_CHANNEL = "prerelease"; irm https://deploy.orbixmx.com/install.ps1 | iex
```

Versión fija o modo portable (sin servicio Windows, extrae en `%LOCALAPPDATA%\Programs\OrbixDeploy`):

```powershell
& ([scriptblock]::Create((irm https://deploy.orbixmx.com/install.ps1))) -Version v0.4.0-beta.4
```

```powershell
& ([scriptblock]::Create((irm https://deploy.orbixmx.com/install.ps1))) -Mode portable
```

Simular sin descargar ni instalar:

```powershell
& ([scriptblock]::Create((irm https://deploy.orbixmx.com/install.ps1))) -DryRun
```

---

## 3. Publicar y automatizar `winget` (`OrbixMX.OrbixDeploy`)

### Paso 1: Primera publicación en `microsoft/winget-pkgs` (una sola vez)

Los manifiestos v1.10.0 validados ya pueden generarse para cualquier release estable con [`scripts/generate-winget-manifests.ps1`](../../scripts/generate-winget-manifests.ps1):

```powershell
.\scripts\generate-winget-manifests.ps1 -Version 0.3.0
```

Valida los archivos localmente con `winget`:

```powershell
winget validate --manifest installers\winget\manifests\o\OrbixMX\OrbixDeploy\0.3.0
```

Para enviarlos a Microsoft:
1. Haz fork de `https://github.com/microsoft/winget-pkgs` (o instala `wingetcreate` con `winget install Microsoft.WingetCreate`).
2. Copia la carpeta `installers/winget/manifests/o/OrbixMX/OrbixDeploy/<VERSION>/` dentro de `manifests/o/OrbixMX/OrbixDeploy/<VERSION>/` en tu fork de `microsoft/winget-pkgs` y abre un Pull Request (o corre `wingetcreate submit installers\winget\manifests\o\OrbixMX\OrbixDeploy\0.3.0`).
3. Una vez aprobado el PR por los bots/mantenedores de `winget-pkgs`, cualquier usuario de Windows podrá ejecutar:

```powershell
winget install OrbixMX.OrbixDeploy
```

```powershell
winget upgrade OrbixMX.OrbixDeploy
```

### Paso 2: Actualización automática en cada release estable

[`.github/workflows/release.yml`](../../.github/workflows/release.yml) ya incluye el job `winget` usando `vedantmgoyal9/winget-releaser@v2`.

- Solo corre en tags **estables** (`vX.Y.Z`, sin `-beta`/`-rc`).
- Si no existe el secret `WINGET_TOKEN`, el paso se omite limpiamente sin fallar el release.
- Para activarlo:
  1. Crea un GitHub Personal Access Token (classic con scope `public_repo`, o fine-grained con permisos de lectura/escritura sobre tu fork de `winget-pkgs`).
  2. Guárdalo en **Settings → Secrets and variables → Actions → New repository secret** con el nombre **`WINGET_TOKEN`**.
  3. A partir del siguiente release estable, GitHub Actions abrirá automáticamente el PR en `microsoft/winget-pkgs` con la nueva versión y su SHA-256.
