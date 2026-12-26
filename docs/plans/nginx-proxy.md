# Plan: Integración con Nginx existente del VPS como borde público (`nginx_https`)

## Objetivo
Permitir que **Orbix Deploy** (`orbixd`, `orbix` CLI y la UI Desktop/Web) configure y gestione dominios con HTTPS automáticamente sobre un **Nginx ya instalado en el servidor Linux**, evitando editar vhosts por SSH cada vez que se agrega o elimina una aplicación cuando Nginx ya ocupa los puertos `:80` y `:443`.

**Alcance operativo**: tras un único bootstrap por SSH con `sudo` (`setup-nginx-bridge.sh`), **toda la operación se hace desde el panel web**: activar/desactivar la integración, configurar TLS (Certbot o certificado wildcard), agregar/quitar dominios `nginx_https` y ver el estado del puente. La CLI usa exactamente el mismo endpoint (`pkg/client`).

## Contexto y problema
- Hoy `internal/adapter/proxy/` únicamente implementa **Caddy embebido** (`caddy/manager.go`).
- El modo `direct_https` levanta `orbix_direct_https` dentro de Caddy en `:443` / `:80`, lo que provoca:
  1. `bind: permission denied` si `orbixd.service` no tiene `AmbientCapabilities=CAP_NET_BIND_SERVICE` (por defecto corre como usuario `orbix` con `NoNewPrivileges=true`).
  2. `bind: address already in use` en VPS donde **Nginx** ya sirve otros sitios o el panel web de Orbix.
- En el estado actual del repo, `docs/guides/UBUNTU.md` solo documenta Nginx como proxy manual para el panel web (`127.0.0.1:9092`).

## Decisión de arquitectura recomendada
**Mantener Caddy embebido (`127.0.0.1:20180`, `orbix_edge`) como router interno de aplicaciones y usar Nginx únicamente como borde público (`:80`/`:443` + TLS).**

```
Internet (:80/:443)
    │
    ▼
Nginx del sistema (TLS / Certbot, vhosts gestionados por Orbix)
    │  proxy_pass http://127.0.0.1:20180  (Host preservado)
    ▼
Caddy embebido orbix_edge (127.0.0.1:20180, Automatic HTTPS desactivado)
    ├─ app-a.dominio.com  ──► 127.0.0.1:<puerto blue/green>
    ├─ /webhooks/*        ──► 127.0.0.1:9091 (aislado, ADR-0003)
    └─ catch-all          ──► 404
```

### Por qué este diseño y no reemplazar Caddy
- Los despliegues *blue-green* (`UpdateAppUpstream`) solo actualizan Caddy en loopback: **no requieren recargar Nginx ni tocar certificados** en cada deploy.
- Se preservan el streaming SSE sin buffering (`flush_interval: -1`), el catch-all `404` y el aislamiento de webhooks (ADR-0003).
- Compatibilidad total con Windows y con instalaciones que solo usan Cloudflare Tunnel o Caddy `direct_https`.

### Nuevo modo de exposición explícito
Añadir `ExposeNginxHTTPS ExposeMode = "nginx_https"` en `internal/core/domain.go`.
- **Sin migración de SQLite**: `application_domains.expose_mode` ya es `TEXT NOT NULL DEFAULT 'cloudflare_tunnel'` sin restricción `CHECK` (`migrations/0005_phase7_direct_https_godaddy.sql`).
- Mantiene comportamiento determinista frente a `direct_https` (Caddy `:80`/`:443`), `cloudflare_tunnel` y `local_only`.
- Permite trazabilidad clara en UI, CLI, auditoría y logs de qué borde gestiona cada dominio.

## Fronteras de seguridad y privilegios mínimos (Linux)
`orbixd` **permanece corriendo como usuario no-root `orbix`**.

1. **Aislamiento de configuración**:
   - `orbixd` propone vhosts en una carpeta propia (`sites_dir`, propiedad de `orbix`); el helper root valida esos bytes y los publica en `/etc/nginx/orbix-sites` (root). Nginx incluye **una sola vez** solo la carpeta publicada (evita TOCTOU de `orbix` a root):
     `include /etc/nginx/orbix-sites/*.conf;`
   - `orbixd` **nunca** necesita permisos de escritura sobre `/etc/nginx/`.
   - Cada dominio se guarda en `/var/lib/orbix/nginx/sites/<hostname>.conf` (solo archivos generados por Orbix; no modifica vhosts existentes del usuario).
2. **No alterar el comportamiento de los sitios existentes del servidor** (regla dura; ver verificación paso 7):
   - **Orden de carga — Orbix siempre al final**: si ningún bloque declara `default_server` en un puerto, Nginx usa como default el *primer* `server` cargado para ese `ip:puerto` ([request_processing](https://nginx.org/en/docs/http/request_processing.html)). En Ubuntu/Debian `nginx.conf` incluye `conf.d/*.conf` **antes** de `sites-enabled/*`, así que un include en `conf.d/00-…` convertiría un vhost de Orbix en default implícito de `:443` (tráfico por IP o SNI desconocido). Por eso el include vive en `/etc/nginx/sites-enabled/zz-orbix-managed` (layout Debian) o `/etc/nginx/conf.d/zz-orbix-managed.conf` (layout nginx.org sin `sites-enabled`), y el bootstrap verifica con `nginx -T` que **todos** los `server` del usuario aparecen antes que los de Orbix; si no puede garantizarlo, aborta sin cambiar nada.
   - **Plantilla sin poder de default ni catch-all**: prohibidos `default_server`, `server_name _`, `server_name ""`, comodines y regex en `server_name`. Cada vhost declara exactamente un hostname validado.
   - **`listen` sin opciones de socket**: solo `listen 80;`, `listen [::]:80;`, `listen 443 ssl;`, `listen [::]:443 ssl;`. Prohibidos `reuseport`, `backlog`, `ipv6only`, `deferred`, `bind`, `so_keepalive`, `fastopen` y `http2` en `listen` (son por `ip:puerto` y chocarían con los del usuario).
   - **Sin colisión de `server_name`**: ante un nombre duplicado Nginx solo emite la advertencia `conflicting server name … ignored` y usa el primero, de modo que el dominio de Orbix fallaría en silencio. El helper rechaza (`status=conflict`) cualquier hostname ya presente como `server_name` en un `server` fuera de `sites_dir` (análisis de `nginx -T`) y además trata como error cualquier `conflicting server name` en la salida de `nginx -t`.
   - **Certbot solo en modo `certonly --webroot`**: nunca el plugin `--nginx`, que reescribe el bloque `server` que coincide con el dominio y podría editar un vhost del usuario. El webroot es `/var/www/orbix-acme` (`root:root`, `0755`), servido solo desde los vhosts de Orbix.
   - **Recarga global, documentada**: `systemctl reload nginx` es graceful (los workers viejos terminan sus peticiones), pero aplica toda la configuración. Si un vhost del usuario está roto, `nginx -t` falla y Orbix no recarga (error visible en la tarjeta de Proxy, sin impacto en tráfico); si el usuario tenía cambios válidos sin recargar, también entran en vigor. Se avisa en la UI y en `docs/guides/UBUNTU.md`.
3. **Validación estricta anti-inyección y path traversal**:
   - Reutilizar `core.NormalizeAndValidateHostname` antes de construir rutas o renderizar plantillas.
   - Prohibido invocar `sh -c` o interpolar entradas en líneas de comandos; solo argumentos fijos en `exec.CommandContext`.
4. **Escritura atómica y rollback**:
   - Escribir archivo en `<hostname>.conf.tmp`, hacer `fsync` + `rename` atómico, validar con `nginx -t` y recargar.
   - Si la validación falla, restaurar la versión previa (o borrar el archivo nuevo) y devolver el error real en `domain.LastError`.
5. **Mecanismo de recarga privilegiada (`NoNewPrivileges=true`)**:
   - **Ojo crítico**: `installers/linux/orbixd.service` define `NoNewPrivileges=true`, lo cual **bloquea `sudo`** (bit setuid). Por eso hay dos opciones explícitas:
     - **Opción A (recomendada — mantiene `NoNewPrivileges=true`)**: un par de unidades systemd instaladas una sola vez por root (`orbix-nginx-reload.path` + `orbix-nginx-reload.service` con `Type=oneshot`). `orbixd` escribe el archivo `.conf` y actualiza un archivo trigger (`/var/lib/orbix/nginx/.reload-request`); la unidad privilegiada ejecuta un script fijo que valida con `nginx -t`, emite/renueva certificado con `certbot` (solo para hostnames que pasen validación regex en el script y vivan en `sites/`), recarga Nginx y escribe el resultado JSON en `/var/lib/orbix/nginx/.reload-status.json` para que `orbixd` lo espere con timeout.
     - **Opción B (alternativa simple)**: drop-in que elimina `NoNewPrivileges=true` + `/etc/sudoers.d/orbix-nginx` limitado exclusivamente a `nginx -t`, `systemctl reload nginx` y `certbot` sin flags arbitrarios. Reduce el aislamiento del daemon y se descarta como default.

> Para HTTPS sin privilegios adicionales en Certbot también se documenta la variante en la que el usuario ya tiene un certificado wildcard (`*.dominio.com`) y solo selecciona TLS `wildcard` con las rutas cert/key en la tarjeta de Proxy del panel web (validadas contra `allowed_cert_dirs`).

## Componentes a implementar

### 1. Configuración y dominio (`internal/config/`, `internal/core/`)
- `internal/core/domain.go`: añadir `ExposeNginxHTTPS ExposeMode = "nginx_https"`.
La configuración se divide en dos niveles para que la web pueda activar la integración sin que `orbixd` reescriba `config.json` (hoy solo la CLI llama a `config.Save`) y sin abrir rutas arbitrarias del sistema de archivos a la API:

**a) Fijada por el instalador — `config.json` (`internal/config/config.go`, struct `NginxConfig`)**. Solo lectura para la API; refleja lo que instaló `setup-nginx-bridge.sh`:
  - `sites_dir` (`string`, default `/var/lib/orbix/nginx/sites`)
  - `upstream_addr` (`string`, opcional; por defecto usa `caddy_proxy_addr`, `127.0.0.1:20180`)
  - `reload_mode` (`"systemd_path" | "sudo" | "direct"`) — default `"systemd_path"` en Linux
  - `trigger_file` (`string`, default `/var/lib/orbix/nginx/.reload-request`)
  - `status_file` (`string`, default `/var/lib/orbix/nginx/.reload-status.json`)
  - `allowed_cert_dirs` (`[]string`, default `["/etc/letsencrypt/live", "/etc/letsencrypt/archive", "/etc/ssl/orbix"]`) — raíces permitidas para certificados wildcard (`archive` es necesario porque los archivos de `live/` son symlinks hacia él y el helper valida tras `realpath`).

**b) Editable en runtime desde la web/CLI — SQLite `system_settings`** (mismo patrón que `cloudflare_*` y `direct_public_ip` en `network_service.go`; **sin migración**, la tabla ya existe en `0001_init.sql`):
  - `nginx_enabled` (`"true"|"false"`, default `false`)
  - `nginx_tls_mode` (`"none" | "certbot" | "wildcard"`, default `"none"`)
  - `nginx_certbot_email` (`string`, requerido si `tls_mode=certbot`)
  - `nginx_wildcard_cert_path` / `nginx_wildcard_key_path` (`string`, requeridos si `tls_mode=wildcard`; deben resolverse —`filepath.Clean` + `EvalSymlinks`— dentro de `allowed_cert_dirs`)
  - Ninguno es secreto (las claves privadas nunca se leen ni se exponen; solo se referencia su ruta en el vhost).

- Tests unitarios en `internal/config/config_test.go` y `internal/core/domain_test.go`.

### 2. Adaptador Nginx (`internal/adapter/proxy/nginx/`)
- `internal/adapter/proxy/nginx/manager.go`:
  - `EnsureSite(ctx, hostname, opts)` — renderiza vhost HTTP (o HTTPS si ya existe cert/wildcard), escribe atómicamente, dispara validación + reload (y emisión TLS si `tls_mode=certbot`), espera confirmación de estado y hace rollback si falla.
  - `RemoveSite(ctx, hostname)` — elimina `<hostname>.conf` de forma segura (no borra certificados por defecto) y dispara validación + reload.
  - `Reconcile(ctx, hostnames)` — regenera estado consistente respecto a SQLite.
  - `Status(ctx)` — reporta si está habilitado, ruta de `sites_dir`, último estado/error de reload y si detecta binario `nginx`/`certbot`.
  - `Probe(ctx)` — verifica que el puente esté instalado **antes** de permitir la activación: `sites_dir` existe y es escribible por `orbix`, y un trigger de tipo `probe` (sin cambios de vhosts) obtiene respuesta del helper en `.reload-status.json` dentro del timeout con `nginx -t` OK. Si `tls_mode=certbot`, el helper informa además si `certbot` está instalado.
  - Los ajustes runtime (`enabled`, `tls_mode`, email, rutas wildcard) se inyectan por parámetro (`Settings`) en cada llamada, sin estado global; así un cambio desde la web aplica sin reiniciar `orbixd`.
- Plantilla de vhost Nginx:
  - `proxy_pass http://<upstream_addr>;`
  - `proxy_http_version 1.1;`
  - Cabeceras: `Host`, `X-Real-IP`, `X-Forwarded-For`, `X-Forwarded-Proto`.
  - Soporte WebSocket (`Upgrade`, `Connection "upgrade"`).
  - `proxy_buffering off;` y `proxy_read_timeout` adecuado para SSE / streaming de LLM.
  - `client_max_body_size` configurable/razonable.
  - Bloque `location ^~ /.well-known/acme-challenge/ { root /var/www/orbix-acme; }` para el reto HTTP-01 de `certbot certonly --webroot`.
  - `listen` y `server_name` restringidos según las reglas de "No alterar el comportamiento de los sitios existentes" (sin `default_server`, sin catch-all, sin opciones de socket, un solo hostname exacto).
- `internal/adapter/proxy/nginx/manager_test.go`:
  - Renderizado HTTP, HTTPS con certbot y HTTPS con wildcard.
  - **Test de invariantes de la plantilla** (tabla sobre los tres modos TLS): la salida nunca contiene `default_server`, `server_name _`, `server_name ""`, `*` ni `~` en `server_name`, ni `reuseport|backlog|ipv6only|deferred|bind|so_keepalive|fastopen|http2` dentro de `listen`; contiene exactamente un `server_name` igual al hostname normalizado.
  - Parsing del `status=conflict` del helper → error de dominio `ErrConflict` con mensaje accionable (`hostname app.example.com is already served by an existing Nginx site (/etc/nginx/sites-enabled/foo)`).
  - Rechazo de hostnames inválidos / intentos de path traversal (`../`, `;`, saltos de línea).
  - Escritura atómica y rollback cuando la validación simulada devuelve error.
  - Timeout y parsing de `.reload-status.json`.
  - Validación de sintaxis real con `nginx -t` (omitida automáticamente si `nginx` no está instalado en el entorno de test).

### 3. Orquestación (`internal/service/network_service.go`)
- Añadir `NginxManager` opcional en `NetworkServiceConfig`.
- En `AddDomainWithMode`:
  - Permitir `core.ExposeNginxHTTPS`.
  - Si `nginx_enabled` es `false`, devolver `ErrConflict` accionable (`nginx integration is not enabled — run the Linux bridge setup once, then enable it in Settings › Proxy or with 'orbix proxy nginx configure --enable'`).
  - Reutilizar opcionalmente la lógica existente de DNS GoDaddy (igual que `ExposeDirectHTTPS`) para crear/mantener el registro `A` cuando haya credenciales GoDaddy configuradas.
  - Invocar `nginxMgr.EnsureSite(...)` (si falla, marcar `TunnelRouteError` y persistir `LastError` o revertir según política consistente con `ExposeDirectHTTPS`).
  - Ejecutar `SyncCaddyRoutes` para que `orbix_edge` (`127.0.0.1:20180`) ya atienda ese `Host`.
- En `RemoveDomain`:
  - Si `binding.ExposeMode == core.ExposeNginxHTTPS`, llamar `nginxMgr.RemoveSite(ctx, hostname)` y limpiar DNS gestionado si era GoDaddy.
- En `UpdateAppUpstream`:
  - **Sin cambios hacia Nginx** (solo actualiza Caddy en loopback durante la promoción blue-green).
- En `syncTunnelIngress`:
  - Confirmar que `ExposeNginxHTTPS` queda excluido (solo entran `ExposeCloudflareTunnel` o legacy vacío).
- Nuevo `GetProxyStatus(ctx)` que combine el estado de Caddy (`Running`, `ProxyAddr`, `RouteCount`) y el de Nginx (`Enabled`, `BridgeInstalled`, `ReloadMode`, `SitesDir`, `TLSMode`, `LastReloadAt`, `LastError`, `ManagedSites`).
- Nuevo `SetupNginx(ctx, actor, NginxSetupRequest)` (análogo a `SetupGoDaddy`/`SetupTunnel`) para **activar/desactivar y configurar desde la web**:
  1. Validar entrada: `tls_mode` en lista cerrada; email con formato válido si `certbot`; rutas wildcard limpias, absolutas y dentro de `allowed_cert_dirs`, existentes y legibles por el helper (lo confirma el `Probe`).
  2. Si `GOOS != linux` → `ErrConflict` (`nginx bridge is only supported on Linux`).
  3. Al **activar**: ejecutar `nginxMgr.Probe(ctx)`; si falla, **no persistir** y devolver `ErrConflict` con el motivo real (`bridge not installed: run 'sudo installers/linux/setup-nginx-bridge.sh'`, `helper did not respond within 10s`, `certbot not installed`…).
  4. Persistir en `system_settings` solo después de que el `Probe` pase.
  5. Si cambió `tls_mode` o el certificado y ya existen dominios `nginx_https`: ejecutar `Reconcile` para regenerar sus vhosts con la nueva TLS; los fallos por dominio quedan en `LastError` sin revertir la activación.
  6. Al **desactivar**: si hay dominios con `expose_mode = nginx_https`, devolver `ErrConflict` listándolos (no se borran vhosts implícitamente); el usuario debe quitarlos o cambiar su modo primero.
  7. Registrar con `s.recordAudit(ctx, actor, "proxy.nginx.setup", "nginx", …)` (valores anteriores y nuevos de `enabled`/`tls_mode`; sin rutas de claves en el log).

### 4. Contratos y API (`pkg/contracts/`, `internal/api/`)
- `pkg/contracts/contracts.go` (y `openapi.yaml`):
  - Documentar `"nginx_https"` como valor válido de `expose_mode` en `AddDomainRequest` / `DomainDTO`.
  - Añadir `ProxyStatusDTO` y `NginxStatusDTO` (sin secretos ni rutas internas innecesarias).
  - Añadir `NginxSetupRequest { enabled bool; tls_mode string; certbot_email string; wildcard_cert_path string; wildcard_key_path string }`.
- `internal/api/handlers_phase3.go` / `server.go` (bajo el mismo grupo autenticado con Bearer + validación de Host que `/tunnel` y `/dns/godaddy`):
  - `handleAddDomain`: aceptar `"nginx_https"`.
  - `GET /api/v1/proxy/status`: expone estado combinado Caddy + Nginx para CLI y UI.
  - `POST /api/v1/proxy/nginx/setup` → `handleNginxSetup` → `network.SetupNginx` (mismo patrón que `handleGoDaddySetup`); responde `NginxStatusDTO`. Errores mapeados con `writeDomainError` (`400` validación, `409` puente no instalado / dominios activos al desactivar / no Linux).
- Tests de integración en `internal/api/nginx_test.go` (test server HTTP real + SQLite temporal + `nginxMgr` falso):
  - Activar con `Probe` OK persiste `system_settings` y `GET /proxy/status` lo refleja.
  - Activar con `Probe` fallido devuelve `409` y **no** persiste nada.
  - Ruta wildcard fuera de `allowed_cert_dirs` o con `..` → `400`.
  - Desactivar con dominios `nginx_https` existentes → `409` con la lista.
  - Cambio de `tls_mode` con dominios existentes dispara `Reconcile`.
  - Sin Bearer token → `401`.

### 5. Bootstrap Linux y CLI (`installers/linux/`, `cmd/orbix/`)
- `installers/linux/setup-nginx-bridge.sh` (ejecutado una sola vez con `sudo` en el VPS):
  - Verifica que `nginx` esté instalado y activo, y que `nginx -t` pase **antes** de tocar nada (si la configuración del usuario ya está rota, aborta y lo informa).
  - Guarda una copia de `nginx -T` previa en `/var/lib/orbix/nginx/baseline-nginx-T.txt` (`root:root`, `0600`) para diagnóstico y para la verificación de no-regresión.
  - Crea `/var/lib/orbix/nginx/sites` con propietario `orbix:orbix` (`0750`) y `/var/www/orbix-acme` (`root:root`, `0755`) como webroot ACME.
  - Instala el include **al final del orden de carga**: `/etc/nginx/sites-enabled/zz-orbix-managed` si `nginx.conf` incluye `sites-enabled/*` después de `conf.d/*`; si no existe ese layout, `/etc/nginx/conf.d/zz-orbix-managed.conf`. Con la carpeta aún vacía, compara `nginx -T` antes/después: el include no debe aportar ningún `server` ni cambiar el default de ningún `ip:puerto`. Valida con `nginx -t` y solo entonces recarga; si algo falla, elimina el include y deja el servidor como estaba.
  - Instala un helper fijo `/usr/local/libexec/orbix-nginx-reload` (`root:root`, `0755`) que:
    - Valida con regex estricta cada archivo y directiva permitida antes de invocar `nginx -t` (lista blanca de directivas; rechaza `default_server`, catch-all, opciones de socket en `listen` y cualquier `include` dentro de `sites/`).
    - **Detecta colisiones**: analiza `nginx -T` y devuelve `status=conflict` (con el archivo que ya declara el nombre) si el hostname nuevo existe como `server_name` en un `server` fuera de `sites_dir`; también falla si `nginx -t` emite `conflicting server name`. En ambos casos restaura la versión previa del `.conf` y no recarga.
    - Opcionalmente ejecuta **solo** `certbot certonly --webroot -w /var/www/orbix-acme -d <hostname>` para hostnames nuevos en `sites/` (solo si el trigger indica `tls_mode=certbot`, con el email recibido validado por regex). Nunca usa el plugin `--nginx`.
    - Ejecuta `systemctl reload nginx` únicamente si `nginx -t` pasa.
    - Escribe el resultado en `.reload-status.json` legible por `orbix`, incluyendo el `request_id` del trigger para correlacionar.
    - Acepta un trigger de tipo `probe` que solo ejecuta `nginx -t` y reporta versión de `nginx`, presencia de `certbot` y legibilidad de las rutas wildcard solicitadas (dentro de `allowed_cert_dirs`), sin recargar ni tocar vhosts. Es lo que usa la activación desde la web.
  - Escribe `nginx.sites_dir`, `trigger_file`, `status_file`, `reload_mode` y `allowed_cert_dirs` en `config.json` de `orbixd` y lo reinicia una sola vez. **No** activa la integración: eso se hace después desde la web o la CLI.
  - Instala y habilita `orbix-nginx-reload.path` y `orbix-nginx-reload.service`.
  - Deja `orbixd.service` con `NoNewPrivileges=true` intacto.
- `cmd/orbix/cmd_phase3.go` (o nuevo `cmd/orbix/cmd_proxy.go`):
  - `orbix proxy status`
  - `orbix proxy nginx configure [--enable|--disable] [--tls none|certbot|wildcard] [--certbot-email ...] [--wildcard-cert ...] [--wildcard-key ...]` — llama a `POST /api/v1/proxy/nginx/setup` vía `pkg/client` (misma ruta que la web). `sites_dir`/`reload_mode` ya no son flags: los fija el instalador en `config.json`.
  - `orbix domains add <app> <hostname> --mode nginx_https`

### 6. Frontend Desktop / Web (`cmd/orbix-desktop/frontend/`)
- `src/lib/orbix.ts`: añadir `GetProxyStatus()` y `SetupNginx(req)` (Wails + WebBridge) y tipos `ProxyStatusDTO`, `NginxStatusDTO`, `NginxSetupRequest`.
- Vistas con selector **Domain Expose Mode** (`DashboardAndApps.tsx`, `AppDetailAndDeployments.tsx`, `InfraAndSettings.tsx`):
  - Añadir opción `External Nginx (VPS :80/:443 + Certbot)` (`value="nginx_https"`).
  - **Mejora incluida (bug detectado al diagnosticar)**: al editar una aplicación existente en `DashboardAndApps.tsx`, hidratar `domainExposeMode` desde el dominio actual en lugar de iniciar siempre en `"cloudflare_tunnel"`.
  - Mostrar aviso claro si el usuario selecciona un modo no configurado (`cloudflare_tunnel` sin túnel o `nginx_https` sin puente Nginx).
- En **Infrastructure / Settings** (`InfraAndSettings.tsx`), tarjeta **Proxy › Nginx del servidor** junto a las de Cloudflare Tunnel y GoDaddy:
  - **Estado**: Caddy loopback, `BridgeInstalled`, habilitado/deshabilitado, modo TLS, sitios gestionados, última recarga y último error.
  - **Puente no instalado**: la tarjeta muestra el comando exacto de bootstrap (`sudo bash setup-nginx-bridge.sh`, desde el tarball de Linux de la release) con botón de copiar y un botón **Volver a comprobar**; el interruptor de activación queda deshabilitado.
  - **Formulario de activación**: interruptor *Habilitar Nginx externo*, selector TLS (`Sin TLS (solo HTTP)` / `Certbot (Let's Encrypt HTTP-01)` / `Certificado wildcard existente`), campo email (solo Certbot) y rutas cert/key (solo wildcard), con validación en cliente que replica la del servidor.
  - **Guardar** llama a `SetupNginx`; mientras corre el `Probe` muestra *Verificando puente…*; los `409` se muestran con el mensaje accionable del servidor (p. ej. qué dominios bloquean la desactivación).
  - En el selector **Domain Expose Mode**, la opción `nginx_https` se muestra deshabilitada con enlace a esta tarjeta mientras `nginx_enabled=false`.

### 7. Documentación y release
- Actualizar `docs/guides/UBUNTU.md` con sección específica para VPS que ya corren Nginx (`setup-nginx-bridge.sh` + `orbix proxy nginx configure --enable` + `orbix domains add --mode nginx_https`).
- Actualizar `docs/architecture/SECURITY.md` con el modelo de privilegios del helper `orbix-nginx-reload`.
- Actualizar `docs/PROGRESS.md` al completar cada fase.
- Mantener `docs/guides/OPERATIONS.md` alineado (incluyendo `CAP_NET_BIND_SERVICE` si alguien elige `direct_https` sin Nginx).

## Fases de implementación
1. **F1 — Core y configuración**: `ExposeNginxHTTPS`, `NginxConfig` (paths del instalador), claves `nginx_*` de `system_settings`, tests unitarios.
2. **F2 — Adaptador Nginx**: renderizado, atomic write, rollback, protocolo trigger/status (incluido `probe`) y tests.
3. **F3 — Servicio, API y contratos**: `NetworkService` (`SetupNginx`, `GetProxyStatus`, `Reconcile` al cambiar TLS), `POST /api/v1/proxy/nginx/setup`, `GET /api/v1/proxy/status`, `openapi.yaml` y tests de integración.
4. **F4 — Bridge Linux y CLI**: `setup-nginx-bridge.sh`, helper `orbix-nginx-reload` (con `probe`), unidades systemd `.path`/`.service`, subcomandos `orbix proxy` sobre el mismo endpoint.
5. **F5 — UI Desktop/Web**: tarjeta **Proxy › Nginx del servidor** con formulario de activación y TLS, opción `nginx_https` condicionada al estado y fix de hidratación de `domainExposeMode`.
6. **F6 — Verificación en VPS real y docs**: prueba end-to-end en Ubuntu con Nginx existente y actualización de guías.

## Plan de verificación y criterios de aceptación
- `go test -race ./...` y `go build ./cmd/orbixd ./cmd/orbix`.
- `npm run build` en `cmd/orbix-desktop/frontend` (`tsc --noEmit` + Vite + sync a `internal/webui/dist`).
- En VPS Ubuntu con Nginx activo en `:80`/`:443`:
  1. `orbixd` sigue corriendo como `orbix` con `NoNewPrivileges=true`.
  1b. **Activación desde la web**: antes del bootstrap, la tarjeta muestra *Puente no instalado* y el interruptor está deshabilitado. Tras ejecutar `setup-nginx-bridge.sh`, **Volver a comprobar** → habilitar con TLS `certbot` desde el panel; `GET /api/v1/proxy/status` devuelve `enabled=true` sin reiniciar `orbixd` ni entrar por SSH. Cambiar a `wildcard` regenera los vhosts existentes; desactivar con dominios `nginx_https` activos devuelve `409`.
  2. Agregar un dominio `nginx_https` desde la UI crea el `.conf`, valida con `nginx -t`, recarga Nginx y responde HTTPS hacia la app a través de `127.0.0.1:20180`.
  3. Un deploy *blue-green* posterior cambia de puerto sin recargar Nginx y sin cortar tráfico.
  4. SSE / WebSockets funcionan extremo a extremo.
  5. Provocar un error de sintaxis simulado activa rollback automático y deja los otros sitios de Nginx funcionando.
  6. Quitar el dominio elimina su `.conf` y recarga Nginx sin tocar vhosts externos del servidor.
  7. **No-regresión de sitios existentes**. Preparación: el VPS tiene al menos un sitio manual en `:80` y `:443` (p. ej. `existente.dominio.com`) **sin** `default_server` explícito en `:443`. Antes de ejecutar el bootstrap, capturar la línea base:
     ```bash
     sudo nginx -T > /tmp/nginx-before.txt
     curl -sk -o /tmp/ip443-before.html -w '%{http_code} %{size_download}\n' https://<IP_DEL_VPS>/
     curl -s  -o /tmp/ip80-before.html  -w '%{http_code} %{size_download}\n' http://<IP_DEL_VPS>/
     curl -sk -o /tmp/site-before.html  -w '%{http_code} %{size_download}\n' https://existente.dominio.com/
     curl -sk -o /tmp/unknown-before.html -w '%{http_code} %{size_download}\n' --resolve desconocido.invalid:443:<IP_DEL_VPS> https://desconocido.invalid/
     ```
     Repetir los mismos `curl` (con sufijo `-after`) después de: (a) el bootstrap, (b) activar Nginx desde la web y (c) agregar un dominio `nginx_https` de Orbix. Criterios:
     - Código HTTP y cuerpo idénticos (`cmp` de los `.html`) para IP en `:80` y `:443`, `existente.dominio.com` y `desconocido.invalid`: Orbix nunca pasa a ser el default ni intercepta hosts ajenos.
     - `diff` entre `nginx -T` antes/después: solo aparecen bloques bajo `/var/lib/orbix/nginx/sites/` y el include `zz-orbix-managed`; ningún archivo del usuario cambia (`sha256sum /etc/nginx/sites-enabled/* /etc/nginx/conf.d/*` sin diferencias salvo el include).
     - `sudo nginx -t` sin advertencias `conflicting server name`.
  8. **Colisión de dominio**: intentar agregar desde la web `existente.dominio.com` como `nginx_https` → la UI muestra `409` con el archivo que ya lo declara; no se crea `.conf`, no se recarga Nginx, y los `curl` del paso 7 siguen idénticos.
  9. **Configuración del usuario rota**: introducir un error de sintaxis en un vhost propio sin recargar → agregar un dominio desde Orbix falla con el error de `nginx -t` visible en la tarjeta de Proxy, se hace rollback del `.conf` de Orbix y Nginx sigue sirviendo la configuración anterior (los `curl` del paso 7 responden igual).

## Riesgos y decisiones (1–6 decididas al iniciar la implementación, 2026-12-25)
1. **Emisión TLS en el helper privilegiado (decidido)**: tres modos `none|certbot|wildcard` elegibles desde la web, default `none`. Certbot solo `certonly --webroot`, en dos fases (vhost HTTP + ACME → certificado → vhost HTTPS). Contrato: `docs/architecture/nginx-bridge-protocol.md`.
2. **Mecanismo privilegiado (decidido)**: `systemd .path` + `Type=oneshot` como default (conserva `NoNewPrivileges=true`); `sudo`/`direct` solo como modos alternativos. El helper es python3 stdlib y lee rutas/upstream de `/etc/orbix/nginx-bridge.json`, nunca del trigger.
3. **Ubicación de `sites_dir` e include (decidido)**: `/var/lib/orbix/nginx/sites` con un único include cargado **al final** (`sites-enabled/zz-orbix-managed` o `conf.d/zz-orbix-managed.conf`) para no convertirse nunca en default implícito; evita dar escritura en `/etc/nginx` al usuario `orbix`.
4. **Criterio de rollback en `AddDomainWithMode` (decidido)**: si Nginx/Certbot falla tras crear DNS y el dominio, se conserva con `TunnelRouteError` + `LastError` para reintento. Excepción: una colisión con un sitio existente del usuario rechaza el alta sin persistir el dominio y **no toca el DNS**: si el hostname colisiona, Nginx de este mismo servidor ya lo sirve, así que el registro A hacia esta IP es el que necesita el sitio existente (y `EnsureARecord` no distingue si Orbix lo creó).
5. **Bootstrap fuera de la web (decidido)**: `setup-nginx-bridge.sh` necesita root una sola vez y **no** se dispara desde el panel; darle a `orbixd` capacidad de instalar unidades systemd o editar `/etc/nginx` rompería el modelo de privilegios mínimos. La web solo detecta el puente (`Probe`), lo activa y lo configura.
6. **Precedencia de configuración (decidido)**: rutas y mecanismo de recarga en `config.json` (instalador); `enabled`/TLS en `system_settings` (web/CLI). La API nunca acepta `sites_dir`, `trigger_file` ni `reload_mode`, para evitar escrituras en rutas arbitrarias.
7. **Alcance futuro**: evaluar si `orbixd` debe detectar automáticamente un conflicto en `:80` al elegir `direct_https` y sugerir `nginx_https` o `local_only` en el mensaje de error.
