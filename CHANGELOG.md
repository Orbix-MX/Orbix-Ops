# Changelog

Todos los cambios relevantes de **Orbix Deploy** se documentan en este archivo.
El formato sigue [Keep a Changelog](https://keepachangelog.com/es-ES/1.1.0/) y las versiones siguen [Semantic Versioning 2.0.0](https://semver.org/).

## [Unreleased]

---

## [v0.3.0-alpha.2] - 2026-12-19

### Added
- **Edición de configuración para aplicaciones publicadas en CLI (`orbix`)**:
  - Se agregó el alias `orbix apps edit <app>` para `orbix apps update <app>`.
  - Nuevos flags `--restart-policy` (`never`, `on-failure`, `always`) y `--keep-releases` en `orbix apps update` / `edit`, enviando únicamente los campos modificados.
- **Edición de configuración para aplicaciones publicadas en Desktop (`orbix-desktop`)**:
  - El botón **Edit** / **Edit Configuration** ahora aparece en la lista de **Applications** y en **App Details** para todas las aplicaciones (no solo borradores).
  - El wizard reconoce cuando se edita una aplicación ya publicada (**Edit Application**), oculta **Save Draft** (evitando degradar apps activas a borrador), muestra **Save Changes** / **Save & Redeploy** y ofrece la casilla opcional **Redeploy after saving** (desmarcada por defecto, indicando que los cambios aplican en el siguiente despliegue).

### Changed
- **Proceso de releases y changelog**:
  - Política de releases actualizada para exigir un changelog detallado en `CHANGELOG.md` y aprobación explícita antes de publicar cualquier versión.
  - `.github/workflows/release.yml` y `scripts/publish-release.ps1` ahora extraen y validan automáticamente las notas de la versión desde `CHANGELOG.md`.
- **Impacto técnico (`orbixd` y SQLite)**:
  - Sin cambios en el esquema de SQLite ni nuevas migraciones; `orbixd` ya soportaba `PATCH /api/v1/apps/{id}` sobre aplicaciones publicadas.

---

## [v0.3.0-alpha.1] - 2026-12-16

### Added
- **Borradores de aplicaciones (Drafts)**:
  - Nueva migración SQLite `0007_application_drafts.sql` agregando la columna `is_draft` en `applications`.
  - Validación diferenciada en dominio (`ValidateDraft` y `ValidationIssues`): permite guardar aplicaciones incompletas (por ejemplo, sin URL de repositorio, sin ruta local o con directorio aún inexistente en el host) sin relajar reglas de seguridad (sigue rechazando credenciales embebidas en `repo_url`, path traversal en `working_dir`, bytes nulos y enums inválidos).
  - La Admin API (`/api/v1/apps`) ahora expone `is_draft`, `deploy_ready` y `validation_errors` en cada aplicación para que la CLI y Desktop muestren con precisión qué campos faltan o son inválidos.
- **CLI (`orbix`)**:
  - Flag `--draft` en `orbix apps create` para registrar borradores sin requerir `--repo` ni `--local-path`.
  - Nuevo comando `orbix apps update <app>` con soporte para editar configuración, mantener `--draft` o finalizar con `--publish`.
  - `orbix apps list` e `orbix apps inspect` muestran el estado de borrador, `deploy_ready` y los errores de validación pendientes.
- **Aplicación de escritorio (`orbix-desktop`)**:
  - Botón **Save Draft** disponible en cualquier paso del **New Application Wizard** (guarda configuración, variables/secretos y Git PAT opcional sin disparar deploy).
  - Soporte para **editar y reanudar borradores** desde **Applications** y **App Details** (**Edit Draft** / **Edit Configuration**) y botón **Mark Ready** cuando todo es válido.
  - Checklist de validación en tiempo real en el paso de revisión y banners informativos con la lista exacta de campos pendientes.

### Changed
- **Bloqueo estricto de deploy si la configuración no es válida**:
  - `DeploymentService.Deploy` valida todas las reglas de dominio y del host (`ValidateForDeploy`) antes de crear registros de deployment, respondiendo `400 validation_error` si algo falta o es inválido.
  - Al completarse exitosamente un deploy de un borrador válido, `is_draft` se limpia automáticamente a `false`.
  - Los webhooks CI/CD (GitHub/Azure) y la recuperación de arranque (`BootRecovery`) ignoran aplicaciones en borrador o con configuración inválida.
  - El botón **Deploy** queda deshabilitado en `Applications`, `App Details`, `Deployments` y el wizard mientras `deploy_ready` sea `false`.

---

## [v0.2.3-a] - 2026-12-16

### Fixed
- **Recuperación resiliente al arranque (`orbixd`)**: se agregaron reintentos con backoff exponencial en el arranque del daemon para recuperar aplicaciones con `desired_state=running` incluso ante arranques lentos del sistema operativo o red tardía.
- **Estado observado en vivo (`orbix-desktop` / API)**: el estado mostrado refleja el proceso real del sistema operativo en lugar de asumir `desired_state`, evitando estados desincronizados en la UI.

### Docs
- Guía completa de instalación y despliegue de aplicaciones en Ubuntu (`docs/guides/UBUNTU.md`).

---

## [v0.2.2] - 2026-12-14

### Added
- Inclusión automática del instalador gráfico de Windows (`OrbixDeploy-Setup-<VERSION>-windows-amd64.exe`) dentro de los artefactos publicados por GitHub Actions en cada release junto con su checksum en `SHA256SUMS.txt`.

---

## [v0.2.1] - 2026-12-14

### Added
- **Servicio de auto-actualización (`orbixd`, `orbix update`, `orbix-desktop`)**:
  - Detección de releases en GitHub, verificación estricta de `SHA256SUMS.txt`, extracción segura, respaldo transaccional y aplicación en caliente o por staging según permisos del sistema.
  - Soporte para canales `stable` y `prerelease`, políticas `manual`, `auto` y `disabled`, y panel de actualización en **Server Settings** de `orbix-desktop`.
- **Herramientas de publicación**: guía `docs/guides/RELEASING.md` y script interactivo `scripts/publish-release.ps1`.

---

## [v0.2.0] - 2026-12-14

### Added
- **Despliegue desde carpeta local (sin GitHub/Azure)**:
  - Nuevo origen `source_type=local` con `local_path` (migración `0006_local_folder_source.sql`), snapshots inmutables con huella SHA-256 y selector nativo de carpetas en `orbix-desktop`.
  - Soporte completo para estrategias `blue-green`, `recreate` y `rollback` sobre despliegues locales, omitiendo configuraciones de Git/webhooks.
