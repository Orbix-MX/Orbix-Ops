# Plan: Servicio de Auto-Actualización de Orbix Deploy

## Objetivo
Implementar un servicio de auto-actualización seguro y multiplataforma para los tres binarios de **Orbix Deploy** (`orbixd`, `orbix` CLI y `orbix-desktop`) consumiendo los artefactos generados por `.github/workflows/release.yml` (`SHA256SUMS.txt` + `.zip` en Windows / `.tar.gz` en Linux) desde GitHub Releases (`Orbix-MX/Orbix-Ops`, público por defecto con soporte opcional para token cifrado).

## Requisitos confirmados
- **Repositorio de releases**: `Orbix-MX/Orbix-Ops` (público por defecto; soporte opcional para GitHub Token cifrado en `system_secrets` o `ORBIX_UPDATE_TOKEN` para evitar rate-limit o apuntar a un fork privado).
- **Modo por defecto**: **Manual con aviso** (`manual`) — comprobación periódica en segundo plano + notificación en Desktop y CLI, con aplicación bajo demanda y opción configurable para modo `auto` o `disabled`.
- **Estrategia de reemplazo**: **Híbrida segura**:
  - Reemplazo atómico con validación previa, backup (`.bak`) y rollback transaccional cuando el directorio de instalación es escribible (p. ej. Windows Service `LocalSystem`, instalaciones en carpetas de usuario, CLI/Desktop en carpetas escribibles).
  - Staging verificado por SHA-256 en `<dataDir>/updates/staged/<version>/` + comando guiado `sudo bash <stagedDir>/install.sh <stagedDir>` cuando el directorio de binarios está protegido (p. ej. Linux `systemd` con `ProtectSystem=strict`).

## Arquitectura por capas

1. **Dominio (`internal/core/update.go`)** — cero dependencias externas/SO:
   - `SemVer`, `ParseSemVer`, `CompareSemVer` (SemVer 2.0.0: `0.1.0-dev < 0.1.0 < 0.2.0`).
   - `UpdateMode` (`manual` | `auto` | `disabled`), `UpdateChannel` (`stable` | `prerelease`), `UpdateState`, `UpdateApplyMode` (`in_place` | `staged_manual`).
   - `UpdatePolicy` con defaults (`Orbix-MX/Orbix-Ops`, `manual`, `stable`, 6h) y validación estricta (`owner/repo`, rangos de intervalo).
   - `ReleaseInfo`, `UpdateStatus`, `ExpectedReleaseAssetName(version, goos, goarch)` y `ParseSHA256Sums`.

2. **Adaptador de Releases y Updater (`internal/adapter/updater/`)**:
   - `github.go`: cliente GitHub Releases API (URL base inyectable para tests reales), descarga en streaming de `SHA256SUMS.txt` y del paquete `.zip`/`.tar.gz`, verificación obligatoria SHA-256 antes de extraer, sin filtrar cabecera `Authorization` en redirecciones cross-host.
   - `extract.go`: extracción segura de `.zip` y `.tar.gz` con allowlist de archivos de Orbix (`orbixd`, `orbix`, `orbix-desktop`, scripts/unit de Linux), prevención de Zip Slip / Tar Slip, rechazo de symlinks y límite anti zip-bomb; staging atómico en `<dataDir>/updates/staged/<version>/` con `manifest.json`.
   - `applier.go`, `applier_windows.go`, `applier_unix.go`:
     - Sonda real de permisos de escritura en el directorio de binarios.
     - Validación de ejecutables staged antes de tocar los activos (`<bin> version` para CLI/daemon; validación PE/header para `orbix-desktop.exe`).
     - Reemplazo transaccional con `.bak` y rollback automático en caso de error; limpieza de `.bak` obsoletos al arrancar.
     - Reinicio diferido seguro del servicio Windows (`OrbixDeploy`) o proceso Desktop sin cortar la respuesta HTTP antes de tiempo; en Linux protegido devuelve `staged_manual` con el comando exacto de `install.sh`.

3. **Servicio de aplicación (`internal/service/update_service.go`)**:
   - Persistencia de política y último estado en `system_settings` (sin nueva migración necesaria) y token opcional cifrado en `system_secrets` (`self_update_github_token`).
   - Bucle periódico en segundo plano (`Start(ctx)` / `Stop()`) integrado en `cmd/orbixd/main.go`.
   - En modo `auto`, descarga y aplica automáticamente solo si `CanSelfApply` (en modo protegido realiza staging una sola vez por versión y notifica).
   - Mutex de operación en curso (`ErrConflict` si ya hay un apply activo) y registro en `audit_events`.

4. **Admin API, Contratos y SDK (`internal/api/handlers_update.go`, `pkg/contracts/`, `pkg/client/`)**:
   - `GET /api/v1/system/update` — estado actual, política y versión disponible.
   - `POST /api/v1/system/update/check` — comprobación inmediata contra GitHub Releases.
   - `PUT /api/v1/system/update/config` — actualización de política y token opcional (nunca devuelto en lectura).
   - `POST /api/v1/system/update/apply` — descarga verificada, staging y aplicación/reinicio (soporta `stage_only`, `restart`, `target_version`).
   - Métodos correspondientes en `pkg/client` y especificación en `pkg/contracts/openapi.yaml`.

5. **CLI (`cmd/orbix/cmd_update.go`) y Daemon (`cmd/orbixd/main.go`)**:
   - `orbix update [status]`, `orbix update check`, `orbix update apply [--stage-only] [--no-restart] [--standalone] [--yes]`, `orbix update config [...]`.
   - Aviso no intrusivo en `orbix status` cuando hay una versión más reciente disponible (omitido en `--json`).
   - Sincronización del propio binario `orbix` cuando reside en un directorio distinto al de `orbixd`, además de modo `--standalone` cuando el daemon no está ejecutándose.
   - `installers/windows/build-release.ps1`: inyectar `-ldflags` también en `wails build` para que `orbix-desktop.exe` reporte la versión real de release.

6. **Aplicación Desktop (`cmd/orbix-desktop`)**:
   - Bindings Wails: `GetDesktopBuildInfo`, `GetUpdateStatus`, `CheckForUpdates`, `UpdateSelfUpdateConfig`, `ApplyUpdate`, `RestartDesktop`.
   - Banner discreto en `App.tsx` cuando hay actualización disponible + indicador de versión en el sidebar.
   - Tarjeta **Self-Update & Releases** en `SettingsView` (`InfraAndSettings.tsx`) con versión actual/nueva, release notes, comprobación manual, aplicación con progreso, botón de reinicio de Desktop, comando `sudo` copiable en modo `staged_manual`, y controles de política (repo, modo, canal, intervalo, token opcional).

## Plan de verificación
1. Unit tests en `internal/core/update_test.go` (SemVer, políticas, parser `SHA256SUMS.txt`, nombres de assets).
2. Unit/integration tests reales en `internal/adapter/updater/updater_test.go` (servidor `httptest` con Releases API + `.zip`/`.tar.gz` + `SHA256SUMS.txt`, mismatch SHA-256, Zip/Tar Slip, reemplazo atómico con backup/rollback y modo `staged_manual`).
3. Unit/integration tests en `internal/service/update_service_test.go` (SQLite real, cifrado de token, modos `manual`/`auto`, auditoría).
4. Integration test E2E en `internal/api/update_test.go` (Admin API + SQLite + `pkg/client` + mock GitHub HTTP real).
5. `go test ./...` en módulo raíz y en `cmd/orbix-desktop`, `npm run build` en `cmd/orbix-desktop/frontend`, y compilación real de `orbixd.exe` y `orbix.exe`.
