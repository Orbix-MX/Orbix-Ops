# Plan: Deploy de Aplicaciones desde Carpeta Local

## Objetivo
Permitir registrar y desplegar aplicaciones en **Orbix Deploy** desde una carpeta local del host (además de repositorios Git), omitiendo todas las configuraciones y funciones de GitHub/Azure DevOps (URL de repo, rama, Git PAT, webhooks CI/CD y `auto_deploy`) para aplicaciones de origen local.

## Decisiones de diseño

1. **Modelo de origen en `core.Application`**:
   - Nuevo tipo `SourceType`: `"git"` (por defecto, retrocompatible) y `"local"`.
   - Nuevo campo `LocalPath string` (ruta absoluta de la carpeta en el host donde corre `orbixd`).
   - Inferencia conveniente en `ApplyDefaults()`: si `SourceType == ""` y `LocalPath != ""` y `RepoURL == ""`, asigna `SourceLocal`; de lo contrario `SourceGit`.
   - Validaciones para `SourceLocal`:
     - `LocalPath` es obligatorio, debe ser ruta absoluta y sin bytes nulos.
     - `RepoURL` debe estar vacío.
     - `Branch` se limpia a `""` (no se asigna `"main"`).
     - `AutoDeploy` debe ser `false` (si es `true`, error de validación).
   - Validaciones para `SourceGit`: idénticas a las actuales (`RepoURL` HTTP/HTTPS sin credenciales embebidas, `Branch` válido, `LocalPath` vacío).

2. **Persistencia SQLite (`migrations/0006_local_folder_source.sql`)**:
   - Migración aditiva y no destructiva:
     - `ALTER TABLE applications ADD COLUMN source_type TEXT NOT NULL DEFAULT 'git';`
     - `ALTER TABLE applications ADD COLUMN local_path TEXT NOT NULL DEFAULT '';`
   - Actualizar `internal/adapter/storage/sqlite/queries/apps.sql`, `sqlcgen` y `repo.go`.
   - `deployments.status` mantiene su `CHECK` intacto: para `local`, la máquina de estados permite `preparing -> installing` directamente sin pasar por `cloning`.

3. **Copia inmutable de carpeta local (`internal/adapter/source/local.go`)**:
   - Mantiene la arquitectura de **releases inmutables** de Orbix (`<releasesDir>/<appID>/rNNNN-<shortID>`), preservando despliegues `blue-green`, `recreate`, `rollback`, `keep_releases`, y `.venv`/binarios aislados sin ensuciar la carpeta de trabajo local.
   - Copia archivos regulares y directorios preservando permisos.
   - Excluye directorios transitorios/de control de versiones: `.git`, `.venv`, `venv`, `__pycache__`, `.pytest_cache`, `.mypy_cache`, `.ruff_cache`, `.orbix`.
   - Protección de seguridad:
     - Verifica que la ruta origen exista y sea un directorio.
     - Rechaza copiar si `releaseDir` está dentro de `localPath` o viceversa (evita recursión infinita).
     - Omite symlinks que apunten fuera de la carpeta origen (evita fuga de archivos del host).
   - Calcula un hash SHA-256 corto del snapshot copiado (`local-<8hex>`) y un resumen (`Local folder snapshot (<N> files)`) para mostrar trazabilidad en `Deployment.CommitSHA` / `CommitMessage`.

4. **Omisión y bloqueo de funciones GitHub/Azure para apps locales**:
   - `DeploymentService.Deploy`: no carga `gitToken`, no invoca `gitClient.Clone`, no entra en etapa `cloning`.
   - `EnvService`: `SetAppGitToken`, `DeleteAppGitToken` rechazan apps `local` con `ValidationError`; `HasAppGitToken` devuelve `false`.
   - `WebhookService`: `Configure` rechaza apps `local` con `ValidationError`; `HandleGitHubDelivery` y `HandleAzureDevOpsDelivery` ignoran/rechazan apps `local`.
   - `ApplicationService`: valida en `Create` y `Update` que `LocalPath` exista y sea un directorio en el host.

5. **Contratos, API, CLI y Desktop UI**:
   - **Contracts / API**: `source_type` y `local_path` en `ApplicationDTO`, `CreateApplicationRequest`, `UpdateApplicationRequest` y `openapi.yaml`.
   - **CLI (`cmd/orbix`)**:
     - `orbix apps create`: nuevos flags `--source` y `--local-path`; `--repo` deja de ser obligatorio si se pasa `--local-path` (mutuamente excluyentes); convierte `--local-path` relativo a absoluto automáticamente; rechaza `--auto-deploy` con `--local-path`.
     - `orbix apps list` / `inspect`: muestra fuente local sin rama ni auto-deploy.
   - **Desktop (`cmd/orbix-desktop`)**:
     - Binding Wails `SelectDirectory(title string)` con diálogo nativo del SO.
     - `NewAppWizardView`: selector **Git Repository** vs **Local Folder** en Paso 1; en modo Local oculta Repo URL, Branch, Git PAT y el checkbox de GitHub Webhook del Paso 4.
     - `ApplicationsView` / `DashboardView`: muestra icono/ruta local y `-` en rama.
     - `AppDetailView`: oculta la pestaña `CI/CD Webhook`, oculta la tarjeta de `Private Repository Credentials`, oculta `Auto Deploy` en configuración y evita consultar endpoints de webhook/git-token.

## Verificación
- Unit tests en `internal/core` (validación `SourceLocal`/`SourceGit`, transición `preparing -> installing`) y `internal/adapter/source` (copia, exclusiones, hash determinista, protección contra symlinks/recursión).
- Test de integración real end-to-end en `internal/api/local_deploy_test.go` (SQLite real, creación de app local, despliegue real con runtime Go, health check, re-deploy, rollback, y rechazo de webhook/git-token).
- `go test ./...` en módulo raíz y en `cmd/orbix-desktop`.
- `npm run build` en `cmd/orbix-desktop/frontend`.
