# Guía para Publicar una Nueva Versión — Orbix Deploy

Esta guía describe el proceso estándar para construir, publicar y verificar una nueva versión de **Orbix Deploy** (`orbixd`, `orbix` CLI y `orbix-desktop`) mediante GitHub Actions (`.github/workflows/release.yml`) para que sea consumida automáticamente por el servicio de auto-actualización.

## Forma rápida (script interactivo)

Puedes ejecutar el script guiado que pide la versión, valida git, corre los tests/builds, crea y empuja el tag y monitorea el workflow hasta que el release quede publicado:

```powershell
.\scripts\publish-release.ps1
```

Opciones útiles:
- `.\scripts\publish-release.ps1 -Version 0.2.1` (pasa la versión directamente)
- `.\scripts\publish-release.ps1 -DryRun` (simula sin crear tag ni hacer push)
- `.\scripts\publish-release.ps1 -SkipTests` (omite las pruebas locales si ya las ejecutaste)
- `.\scripts\publish-release.ps1 -SkipWait` (no espera el término del workflow en Actions)

---

## 1. Convención de versiones (SemVer 2.0.0)

El workflow de release se dispara al empujar cualquier tag que comience con `v`:

- **Canal `stable`** (por defecto en clientes): `vMAJOR.MINOR.PATCH` (ejemplo: `v0.2.1`, `v0.3.0`, `v1.0.0`).
- **Canal `prerelease`**: `vMAJOR.MINOR.PATCH-<etiqueta>` (ejemplo: `v0.3.0-rc.1`, `v0.3.0-beta.1`). Para que GitHub lo trate como pre-release, márcalo como *Pre-release* en la interfaz de GitHub Releases.

> **Regla de oro:** nunca reutilices ni reescribas un tag que ya fue publicado y descargado por usuarios. Si necesitas corregir algo, publica un nuevo patch (`v0.2.1` → `v0.2.2`).

---

## 2. Checklist previo al release

Antes de crear el tag, verifica que todo esté probado y commiteado en `main`:

1. **Correr pruebas del módulo raíz**:
   ```powershell
   go test ./...
   ```
2. **Correr pruebas y build de `orbix-desktop`**:
   ```powershell
   Push-Location cmd\orbix-desktop; go test ./...; Pop-Location
   ```
   ```powershell
   Push-Location cmd\orbix-desktop\frontend; npm run build; Pop-Location
   ```
3. **Actualizar `CHANGELOG.md` y documentación**:
   - Agrega una sección detallada `## [vX.Y.Z] - YYYY-MM-DD` en `CHANGELOG.md` explicando claramente todos los cambios (Added / Changed / Fixed / Security / Docs).
   - **Aprobación obligatoria**: revisa y aprueba explícitamente el texto final del changelog antes de crear o empujar el tag (requisito obligatorio también para cualquier agente IA que prepare el release).
   - Actualiza `docs/PROGRESS.md` y guías afectadas si hubo cambios operativos.
4. **Commitear y empujar `main` ANTES de etiquetar**:
   ```powershell
   git status
   ```
   ```powershell
   git push origin main
   ```

> **Importante:** el tag apunta al commit actual (`HEAD`). Si creas el tag antes de commitear y empujar tus cambios, el release se compilará sin esos cambios.

---

## 3. Crear y empujar el tag de versión

Sustituye `v0.2.1` por la versión que vas a publicar:

```powershell
git tag -a v0.2.1 -m "Release v0.2.1"
```

```powershell
git push origin v0.2.1
```

---

## 4. Qué ejecuta GitHub Actions automáticamente

Al detectar el tag `v*`, el workflow `.github/workflows/release.yml` corre 3 jobs (~4–6 minutos en total):

1. **`build-linux` (`ubuntu-latest`)**:
   - Compila `orbixd` y `orbix` para `linux/amd64` y `linux/arm64` inyectando `Version`, `Commit` y `BuildDate` vía `-ldflags`.
   - Empaqueta los binarios junto con `orbixd.service`, `install.sh` y `uninstall.sh` en:
     - `orbix-deploy-<VERSION>-linux-amd64.tar.gz`
     - `orbix-deploy-<VERSION>-linux-arm64.tar.gz`
2. **`build-windows` (`windows-latest`)**:
   - Asegura **Inno Setup 6 (`ISCC.exe`)** e invoca `installers/windows/build-release.ps1 -Version <VERSION> -RequireInstaller`:
     - Compila `orbixd.exe`, `orbix.exe`, el frontend React, `orbix-desktop.exe` (Wails v2, con versión inyectada por `-ldflags`) y el instalador gráfico Inno Setup.
   - Genera y sube ambos artefactos de Windows:
     - `OrbixDeploy-Setup-<VERSION>-windows-amd64.exe` (instalador gráfico para instalaciones nuevas)
     - `orbix-deploy-<VERSION>-windows-amd64.zip` (paquete consumido por el auto-updater)
3. **`publish` (`ubuntu-latest`)**:
   - Descarga todos los artefactos y genera `SHA256SUMS.txt` (`sha256sum * > SHA256SUMS.txt`).
   - Extrae automáticamente las notas detalladas de la sección `## [vX.Y.Z]` desde `CHANGELOG.md` y crea el GitHub Release en `Orbix-MX/Orbix-Ops` con esa descripción y los archivos adjuntos.

---

## 5. Monitorear el workflow

Puedes seguir el estado desde GitHub (`https://github.com/Orbix-MX/Orbix-Ops/actions`) o desde PowerShell:

```powershell
(Invoke-RestMethod -Uri "https://api.github.com/repos/Orbix-MX/Orbix-Ops/actions/runs?per_page=3" -Headers @{"User-Agent"="orbix-deploy"}).workflow_runs | Select-Object id, name, head_branch, status, conclusion | Format-Table -AutoSize
```

Espera hasta ver `status: completed` y `conclusion: success`.

---

## 6. Verificar el release con el auto-updater

1. **Comprobar que el release y su SHA-256 son detectados**:
   ```powershell
   orbix update check
   ```
2. **Probar descarga, verificación `SHA256SUMS.txt` y extracción sin reemplazar binarios**:
   ```powershell
   orbix update apply --stage-only
   ```
3. **Aplicar la actualización en un host de prueba**:
   ```powershell
   orbix update apply --yes
   ```
4. **Confirmar la nueva versión activa** tras el reinicio del servicio (`orbixd`):
   ```powershell
   orbix version
   ```
   ```powershell
   orbix status
   ```

---

## 7. Build local opcional con instalador Windows (`.exe`)

El instalador `OrbixDeploy-Setup-<VERSION>-windows-amd64.exe` ya se compila y publica automáticamente en cada GitHub Release (incluyendo su hash en `SHA256SUMS.txt`). Si necesitas generarlo localmente (requiere Inno Setup 6):

```powershell
.\installers\windows\build-release.ps1 -Version 0.2.1 -RequireInstaller
```

El instalador se genera en `dist\OrbixDeploy-Setup-0.2.1-windows-amd64.exe`.
