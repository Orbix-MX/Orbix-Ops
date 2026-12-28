# Changelog

Todos los cambios relevantes de **Orbix Deploy** se documentan en este archivo.
El formato sigue [Keep a Changelog](https://keepachangelog.com/es-ES/1.1.0/) y las versiones siguen [Semantic Versioning 2.0.0](https://semver.org/).

## [Unreleased]

### Added
- **Acceso de agentes de IA a los logs por MCP (solo lectura)**: `orbixd` incluye un servidor MCP
  opcional en `127.0.0.1:9093/mcp`, apagado por defecto, con las herramientas `list_log_apps`,
  `get_logs`, `follow_logs` y `get_deployment_log`. Se activa con `orbix mcp configure --enable` y
  un reinicio de `orbixd`.
- **Permiso por app**: `orbix apps agent-logs enable|disable|status` o el interruptor en Live Logs.
  Está apagado en todas las apps, también en las existentes. No afecta `orbix logs` ni Live Logs.
- **Tokens de agente**: `orbix agents tokens create|list|revoke` o Server Settings. Cada token tiene
  lista de apps (o `*`) y expiración (90 días por defecto, máximo 1 año), y se muestra una sola vez.
- **Agentes conectados**: vista nueva, contador en el Dashboard y `orbix agents sessions
  list|disconnect`, con la actividad de las últimas 24 horas.

### Security
- Apagar el permiso de una app o revocar un token corta las lecturas abiertas. El token de admin no
  sirve en el MCP.
- Los logs se entregan a los agentes marcados como datos no confiables, sin secuencias de terminal ni
  texto invisible y con una redacción extra de credenciales. Un agente podría aun así seguir
  instrucciones escritas en un log: dale permisos mínimos (ver `docs/architecture/SECURITY.md`).

### Impacto
- `orbixd`: listener nuevo solo si se activa; dependencia nueva `modelcontextprotocol/go-sdk`.
- `orbix` CLI: comandos `apps agent-logs`, `agents` y `mcp`.
- `orbix-desktop` y Web UI: interruptor, tokens y vista de agentes.
- SQLite: migraciones `0010_agent_log_access` y `0011_agent_tokens`, automáticas al arrancar.

---

## [v0.4.0-beta.4] - 2026-12-26

> Pre-release de corrección: la ruta pública de webhooks persiste entre reinicios del daemon.

### Fixed
- **La ruta pública de webhooks sobrevive al reinicio de `orbixd`**: el hostname de
  `orbix webhook configure --hostname` (ruta `/webhooks/*` en Caddy hacia el listener aislado)
  vivía solo en memoria y se perdía al reiniciar el daemon o el servicio, de modo que GitHub y
  Azure recibían 404 hasta volver a configurar. Ahora se guarda en `system_settings`
  (`webhook_ingress_hostnames`) y se restaura en el arranque antes del primer sync de Caddy.
- **Varios hostnames de webhook a la vez**: configurar un hostname nuevo ya no reemplaza el
  anterior; todos apuntan al mismo listener y la app se distingue por la ruta
  `/webhooks/{github|azure}/<app_id>`. Sin migración de SQLite.

### Impacto
- `orbixd`: persiste y restaura los hostnames de webhook. Si configuraste uno antes de esta
  versión, vuelve a ejecutar `orbix webhook configure --hostname` una vez para que quede guardado.
- `orbix` CLI y `orbix-desktop`: sin cambios.
- SQLite: sin migraciones nuevas.

---

## [v0.4.0-beta.3] - 2026-12-26

> Pre-release: filtro por ruta en webhooks de GitHub para monorepos. Incluye una migración SQLite nueva.

### Added
- **Filtro por ruta en webhooks de GitHub (monorepos)**: cada app puede declarar `watch_paths`
  (`dir/**`, `archivo.json`, `dir/*.ts`); un push a la rama solo despliega si toca alguna ruta. Sin
  filtro, el comportamiento no cambia. Si la lista de archivos del push puede estar incompleta (sin
  commits o 20+ commits) se despliega igual (fail-open). Los pushes de Azure DevOps no se filtran.
  - `orbixd`: nuevo endpoint `PUT /api/v1/apps/{idOrName}/webhook/paths`, que no rota el secreto;
    `POST .../webhook` acepta `watch_paths` opcional y `GET .../webhook` lo devuelve. El motivo del
    evento ignorado o aceptado queda en el historial de entregas.
  - `orbix` CLI: `orbix webhook paths <app> [patrones...] | --clear`, `--paths` en
    `webhook configure` y "Watch Paths" en `webhook status`.
  - `orbix-desktop` / UI web: campo "Watch Paths" y botón "Save Paths" en la pestaña CI/CD Webhook.
- **Migración SQLite `0009_webhook_watch_paths`**: columna `applications.watch_paths` (JSON, por
  defecto `[]`); reversible.

### Docs
- `docs/guides/OPERATIONS.md` y `openapi.yaml`: configuración de `watch_paths` y el nuevo endpoint.

### Impacto
- `orbixd`: aplica la migración `0009` al arrancar. Las apps existentes quedan sin filtro.
- `orbix` CLI y `orbix-desktop`: nuevos comandos y campo; conviene actualizarlos junto con el daemon.
- Helper `orbix-nginx-reload`: sin cambios, no hace falta reinstalarlo.

### Notas
- Los pushes de más de 20 commits despliegan todas las apps filtradas (umbral conservador).

---

## [v0.4.0-beta.2] - 2026-12-26

> Pre-release de correcciones del puente Nginx. Sigue sin validarse de punta a punta en un VPS Ubuntu real.

### Fixed
- **Falso conflicto al exponer un dominio con `nginx_https`**: el helper `orbix-nginx-reload` rechazaba cualquier aviso `conflicting server name` de `nginx -t`, aunque el nombre duplicado fuera de sitios propios del servidor y Orbix no participara (por ejemplo, otro vhost declarado dos veces en `:80`). El dominio quedaba en `error` sin motivo. Ahora solo bloquea la recarga si el aviso nombra un hostname gestionado por Orbix; los conflictos ajenos se dejan como están, igual que hace Nginx.
- **El auto-update no dejaba el instalador del puente Nginx**: tras actualizar, el directorio de staging solo contenía binarios e `install.sh`, así que reinstalar el helper requería bajar el tarball a mano. Ahora se dejan `setup-nginx-bridge.sh`, `orbix-nginx-reload` y sus unidades `.path`/`.service` en `/var/lib/orbix/updates/staged/<versión>/`; nunca se aplican solos ni cuentan como binarios. `setup-nginx-bridge.sh` los busca junto a sí cuando falta la carpeta `nginx-bridge/`.

### Docs
- `docs/guides/UBUNTU.md`: verificar el tarball con `SHA256SUMS.txt` antes del bootstrap, y ubicación de los archivos del puente dejados por el auto-update (con su nota de confianza).

### Impacto
- `orbixd`: el updater acepta los archivos del puente en el staging.
- Helper root `orbix-nginx-reload`: **requiere reinstalarse** (`sudo bash setup-nginx-bridge.sh`) para recibir la corrección; el auto-update no reemplaza el helper.
- `orbix` CLI y `orbix-desktop`: sin cambios.
- SQLite: sin migraciones nuevas.

### Notas de actualización
- Si vienes de `v0.4.0-beta.1`, el auto-update a esta versión todavía lo hace el updater anterior, que no deja los archivos del puente. Para reinstalar el helper usa el tarball de Linux de esta release (verificado con `SHA256SUMS.txt`). A partir de esta versión, las siguientes actualizaciones sí los dejarán en el staging.

---

## [v0.4.0-beta.1] - 2026-12-26

> Pre-release: el puente Nginx está verificado con pruebas unitarias e integración en Windows, pero **todavía no en un VPS Ubuntu real**. Úsalo primero en un servidor de pruebas.

### Added
- **Nuevo modo de exposición `nginx_https` (Nginx existente del VPS como borde público)**: para servidores donde Nginx ya ocupa `:80`/`:443`. Orbix genera un vhost por dominio que Nginx sirve con TLS y reenvía al edge interno de Caddy (`127.0.0.1:20180`). Los deploys blue-green siguen actualizando solo Caddy y **no recargan Nginx**.
- **Activación y configuración desde el panel web**: tarjeta **Settings › Proxy › Nginx** con estado del puente (instalado, habilitado, versión de Nginx, Certbot detectado, sitios gestionados, última recarga y último error), comando de bootstrap copiable cuando el puente no está instalado y formulario para habilitar/deshabilitar y elegir TLS: `none` (solo HTTP), `certbot` (Let's Encrypt HTTP-01 con `certbot certonly --webroot`) o `wildcard` (certificado existente).
- Opción **External Nginx (VPS :80/:443)** en los selectores de modo de exposición del asistente de aplicaciones, del detalle de aplicación y de la vista de dominios; queda deshabilitada mientras la integración esté apagada.
- **API**: `GET /api/v1/proxy/status` (estado combinado Caddy + Nginx) y `POST /api/v1/proxy/nginx/setup`; `expose_mode` acepta `nginx_https`. Documentado en `openapi.yaml`.
- **CLI**: `orbix proxy status` y `orbix proxy nginx configure [--enable|--disable] [--tls none|certbot|wildcard] [--certbot-email] [--wildcard-cert] [--wildcard-key]`; `orbix domains add --mode nginx_https`.
- **Instalador Linux** `installers/linux/setup-nginx-bridge.sh` (bootstrap único con `sudo`, idempotente, con `--dry-run`): guarda una copia de `nginx -T`, instala el include gestionado al **final** del orden de carga (`sites-enabled/zz-orbix-managed` o `conf.d/zz-orbix-managed.conf`), el helper privilegiado `/usr/local/libexec/orbix-nginx-reload` (python3, solo stdlib) y las unidades `orbix-nginx-reload.path`/`.service`. No activa la integración ni modifica vhosts existentes. El tarball de Linux de la release incluye `setup-nginx-bridge.sh` y la carpeta `nginx-bridge/`.

### Changed
- `orbixd` regenera en segundo plano, al arrancar, los vhosts gestionados por Orbix cuando la integración Nginx está habilitada.
- `config.json` incorpora la sección `nginx` (rutas fijadas por el instalador); el estado habilitado y el modo TLS se guardan en `system_settings` y se editan desde la web o la CLI sin reiniciar el daemon.
- `installers/linux/uninstall.sh` retira el puente Nginx (include, helper, unidades y vhosts publicados) validando `nginx -t` antes de recargar. Conserva certificados y los vhosts propuestos por Orbix.

### Fixed
- Al editar una aplicación existente, el asistente ya no reinicia el modo de exposición a `cloudflare_tunnel`: lo toma del dominio actual de la aplicación.

### Security
- `orbixd` sigue corriendo como `orbix` con `NoNewPrivileges=true`. Solo propone vhosts en su carpeta; el helper root valida cada propuesta con una **lista blanca de directivas** (sin `include`, `default_server`, `server_name` comodín, opciones de socket en `listen`, `root`/`proxy_pass` ajenos ni certificados fuera de las rutas permitidas) y publica esos mismos bytes en `/etc/nginx/orbix-sites` (propiedad de root), que es lo único que Nginx incluye. Esto cierra la ventana entre validación y recarga.
- **No altera los sitios existentes del servidor**: el include de Orbix nunca puede convertirse en servidor por defecto, un dominio ya declarado por un vhost propio se rechaza con `409` indicando el archivo que lo declara, cada cambio pasa `nginx -t` antes de `systemctl reload nginx` y, si falla, se restaura la configuración publicada anterior.
- Ante una colisión de dominio Orbix no persiste el dominio y **no borra registros DNS** (el registro A existente lo necesita el sitio que ya sirve ese nombre).
- Certbot solo se invoca como `certonly --webroot` (nunca el plugin `--nginx`, que edita vhosts). Todos los comandos se ejecutan con listas de argumentos, sin shell.

### Impacto
- `orbixd`: nuevo adaptador `internal/adapter/proxy/nginx`, nuevos endpoints y reconciliación al arrancar. Sin cambios para instalaciones que no usan `nginx_https`.
- `orbix` CLI: nuevos subcomandos `proxy`.
- `orbix-desktop` y panel web: tarjeta de Proxy, nueva opción de exposición y fix del asistente.
- SQLite: **sin migraciones nuevas** (`expose_mode` ya era `TEXT` sin `CHECK`; los ajustes usan `system_settings`).
- Linux: el puente requiere `nginx`, `python3` y `systemd`; `certbot` solo para el modo `certbot`. En Windows la tarjeta muestra "solo disponible en Linux".

### Docs
- Plan `docs/plans/nginx-proxy.md`, contrato `docs/architecture/nginx-bridge-protocol.md`, sección **Usar el Nginx existente del VPS** en `docs/guides/UBUNTU.md`, modelo de amenazas en `docs/architecture/SECURITY.md` y `docs/PROGRESS.md`.

### Tests
- Adaptador Nginx: renderizado de los tres modos TLS e invariantes de la plantilla, rollback, flujo Certbot en dos fases, transportes y estado no bloqueante.
- Servicio y API: activación con y sin puente, desactivación con dominios activos, colisiones sin tocar DNS, reconciliación asíncrona y autenticación.
- Helper Python (21 casos con `nginx`/`systemctl`/`certbot` simulados): lista blanca, colisiones, symlinks, manipulación tras validar, restauración ante fallo y argumentos de Certbot.

---

## [v0.3.1-beta.2] - 2026-12-25

### Fixed
- **Live Logs en el panel web**: las líneas de log no aparecían en el navegador. `orbixd` emite eventos SSE con nombre (`event: log`) y el bridge web solo escuchaba `onmessage`, que ignora eventos con nombre. Ahora el bridge escucha el evento `log`. `orbix-desktop` no estaba afectado.
- **Deployments en tiempo real**: la vista **Deployments** y la pestaña de deployments del detalle de aplicación ya no requieren recargar. Se actualizan cada 3 s mientras hay un deployment activo y cada 10 s en reposo, incluidos deploys disparados por webhook. Aplica al panel web y a `orbix-desktop`.

### Changed
- `orbixd`: el endpoint `GET /api/v1/apps/{app}/logs?follow=true` envía `X-Accel-Buffering: no` para que proxies como Nginx no retengan el stream SSE. Detrás de Nginx sigue siendo recomendable `proxy_buffering off;` y un `proxy_read_timeout` amplio.

### Impacto
- `orbixd`: incluye el bundle web corregido y la nueva cabecera SSE.
- `orbix` CLI: sin cambios.
- `orbix-desktop`: actualización automática de deployments.
- SQLite: sin migraciones nuevas.

### Tests
- Nuevo test de integración `TestWebServerLogStreamSSE` (historial y línea en vivo por SSE, con sesión web).

---

## [v0.3.1-beta.1] - 2026-12-21

### Added
- `orbixd` detecta Node.js por `package.json` después de Python y Go. Admite proyectos Git y locales, muestra las versiones de Node.js y npm y supervisa el proceso con el puerto asignado en `PORT`.
- La CLI `orbix` admite `--runtime node` y `orbix runtimes inspect node`. El asistente de `orbix-desktop` y del panel web ofrece **Node.js (npm)**.

### Changed
- Los despliegues Node usan `npm ci` con archivo de bloqueo o `npm install` sin él, incluyen dependencias de desarrollo y ejecutan `npm run build` si existe el script. Se requiere `scripts.start` o un comando de arranque personalizado. Las copias locales de proyectos Node excluyen `node_modules`.
- La migración SQLite `0008_node_runtime.sql` admite `node` y conserva aplicaciones, borradores e historial. La reversión queda bloqueada mientras haya aplicaciones configuradas con ese tipo.

### Security
- Node.js y npm deben estar en el PATH de la cuenta de `orbixd`. Los scripts se ejecutan con sus permisos. Usa únicamente proyectos de confianza.

### Docs
- Se incluye `examples/node-agent` y se actualizan el README y la guía de Ubuntu. Los sitios estáticos requieren un servidor.

---

## [v0.3.0] - 2026-12-21

> Release estable que incluye el **Panel Web integrado en `orbixd` para VPS** y consolida los cambios de `v0.3.0-alpha.1` (borradores y validación previa a deploy) y `v0.3.0-alpha.2` (edición de aplicaciones publicadas y automatización de changelog).

### Added
- **Panel Web integrado en `orbixd` para despliegue en VPS**:
  - Se embebe el frontend React de `orbix-desktop` dentro del binario `orbixd` (`internal/webui/` con `//go:embed all:dist`), habilitado de forma opt-in mediante un listener HTTP independiente (`web.enabled`, por defecto deshabilitado en `127.0.0.1:9092`).
  - Reutiliza el mismo código de interfaz mediante un bridge dual en `cmd/orbix-desktop/frontend/src/lib/orbix.ts` (Wails en escritorio; `fetch` con cookies + `X-Orbix-CSRF` y `EventSource` SSE para **Live Logs** en navegador).
  - Nueva pantalla de inicio de sesión (`LoginView`), indicador de sesión `Web · <usuario>`, botón **Sign out**, tarjeta **Web Console Session** en **Server Settings**, ocultado del selector nativo de carpetas en modo web y favicon SVG inline.
- **CLI de administración Web (`orbix web`)**:
  - Nuevos subcomandos `orbix web status`, `orbix web configure` (`--enable`, `--disable`, `--addr`, `--username`, `--allowed-hosts`, `--clear-allowed-hosts`, `--trust-proxy`, `--session-ttl-hours`), `orbix web set-password` (`--username`, `--password-stdin`, `--enable`, con entrada oculta en terminal en Windows y Linux), `orbix web enable` y `orbix web disable`.
  - Nuevos flags en `orbixd serve`: `--web-enabled`, `--web-addr` y `--web-allowed-hosts`, además de variables de entorno `ORBIX_WEB_*`.
- **Borradores de aplicaciones y edición de aplicaciones publicadas (consolidado desde `v0.3.0-alpha.1` y `v0.3.0-alpha.2`)**:
  - Soporte para guardar/editar borradores (`is_draft`, `deploy_ready`, `validation_errors`, migración `0007_application_drafts.sql`) y editar aplicaciones ya publicadas en `orbix` (`orbix apps edit` / `update`) y `orbix-desktop`.

### Security
- **Autenticación y endurecimiento del panel Web (`internal/config/password.go`, `internal/api/web_auth.go`, `internal/api/web_server.go`)**:
  - Credenciales dedicadas almacenadas como hash `PBKDF2-HMAC-SHA256` (600,000 iteraciones, salt aleatorio de 128 bits, comparación en tiempo constante, longitud mínima de 10 caracteres).
  - Arranque *fail-closed*: `orbixd` rehúsa iniciar si `web.enabled=true` y no existe contraseña configurada.
  - Sesiones en memoria con cookie `orbix_session` (`HttpOnly`, `SameSite=Strict`, `Secure` automático detrás de HTTPS/reverse proxy), validación obligatoria de token `X-Orbix-CSRF` y `Origin` en mutaciones, allowlist opcional de cabecera `Host` (`web.allowed_hosts`), rate limiting por IP (5 intentos fallidos cada 15 minutos con `429 Retry-After`) y cabeceras `CSP`, `HSTS`, `X-Frame-Options: DENY` y `X-Content-Type-Options: nosniff`.
  - El Admin API en loopback (`127.0.0.1:9090`) y el Webhook Ingress (`127.0.0.1:9091`) permanecen estrictamente aislados (ADR-0003 intacto).

### Changed
- **Pipelines de compilación y release**:
  - `npm run build` en `cmd/orbix-desktop/frontend` sincroniza automáticamente `dist/` hacia `internal/webui/dist/`.
  - `.github/workflows/release.yml` (Linux AMD64/ARM64) e `installers/windows/build-release.ps1` compilan el frontend antes de compilar `orbixd` para que todos los binarios publicados incluyan el panel web embebido.
- **Impacto técnico (`orbixd`, `orbix`, `orbix-desktop`, SQLite)**:
  - `orbixd`: incorpora el listener web opt-in y el bundle SPA embebido.
  - `orbix`: añade el grupo de comandos `orbix web`.
  - `orbix-desktop`: sin cambios disruptivos en escritorio; comparte el frontend actualizado.
  - SQLite: sin nuevas migraciones respecto a `v0.3.0-alpha.2` (si actualizas desde `v0.2.2`, se aplica automáticamente `0007_application_drafts.sql`).

### Docs
- Plan de arquitectura en `docs/plans/web-ui.md`, actualización del modelo de amenazas en `docs/architecture/SECURITY.md` y guía paso a paso de configuración web en VPS (Caddy, Nginx y Cloudflare Tunnel) en `docs/guides/UBUNTU.md`.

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
