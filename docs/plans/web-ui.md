# Plan: Web UI integrada en `orbixd` para exposición en VPS

## Objetivo
Reutilizar el frontend React existente de `orbix-desktop` para ofrecer una interfaz web completa servida directamente por `orbixd` mediante un listener HTTP opt-in, lista para exponerse de forma segura desde un servidor VPS detrás de un reverse proxy HTTPS (Caddy, Nginx o Cloudflare Tunnel).

## Requisitos confirmados
1. **Empaquetado**: Integrado en `orbixd` como listener web opt-in (deshabilitado por defecto). Un solo binario en el VPS.
2. **Autenticación**: Usuario y contraseña dedicados (almacenados como hash seguro PBKDF2-HMAC-SHA256, configurables mediante CLI `orbix web ...` o variables de entorno), intercambiados por cookie de sesión `HttpOnly; SameSite=Strict` (+ `Secure` bajo HTTPS), con protección CSRF y rate limiting de login.
3. **Exposición en VPS**: Escucha en loopback (`127.0.0.1:9092`) por defecto (o dirección configurable) para exponerse mediante Caddy, Nginx o Cloudflare Tunnel del VPS, respetando `X-Forwarded-Proto` / `X-Forwarded-For` cuando `trust_proxy` está activo y validando `allowed_hosts` cuando se configure.

## Fronteras de arquitectura y seguridad
- **Aislamiento del Admin API (ADR-0003 intacto)**:
  - El Admin API (`127.0.0.1:9090`) mantiene exactamente sus guardas actuales (`ensureLoopbackBind`, `loopbackHostGuard`, `bearerAuthGuard`).
  - El listener Web (`cfg.Web.Addr`, por defecto `127.0.0.1:9092`) es un `http.Server` independiente que solo arranca si `cfg.Web.Enabled == true`.
- **Fail-closed en arranque**:
  - Si `web.enabled == true` y no existe una contraseña configurada (`password_hash`, `ORBIX_WEB_PASSWORD_HASH` o `ORBIX_WEB_PASSWORD`), `orbixd` rechaza arrancar el servidor web con un error accionable.
- **Hash de contraseñas sin dependencias externas**:
  - `crypto/pbkdf2` (stdlib Go 1.24+) con SHA-256, 600,000 iteraciones, salt aleatorio de 16 bytes, verificación en tiempo constante (`crypto/subtle`). Formato: `pbkdf2-sha256$600000$<salt-b64>$<hash-b64>`.
- **Sesiones y CSRF**:
  - Sesiones en memoria con ID de 256 bits, TTL configurable (`session_ttl_hours`, defecto 12h), expiración deslizante, límite máximo de sesiones concurrentes (64) y limpieza de expiradas.
  - Cookie `orbix_session`: `HttpOnly`, `SameSite=Strict`, `Path=/`, `Secure` automático si la petición llega sobre HTTPS (`r.TLS != nil` o `trust_proxy && X-Forwarded-Proto: https`).
  - Token CSRF de 256 bits por sesión validado en cabecera `X-Orbix-CSRF` para toda mutación (`POST`, `PUT`, `PATCH`, `DELETE`), más validación de `Origin` contra el `Host` efectivo.
- **Rate limiting anti fuerza bruta**:
  - Límite por IP cliente en `POST /api/web/auth/login` (5 intentos fallidos por ventana de 15 minutos, respuesta `429 Too Many Requests` con `Retry-After`).
- **Cabeceras de seguridad**:
  - `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, `Content-Security-Policy` restrictiva, y `Strict-Transport-Security` bajo HTTPS.
- **Reutilización de handlers**:
  - `AdminServer` expone el registro de rutas `/api/v1/*` sin acoplarlo a `loopbackHostGuard` ni `bearerAuthGuard`, de modo que `WebServer` monta los mismos handlers detrás de `webSessionGuard` + `webCSRFGuard`.

## Componentes a implementar

### 1. Configuración y contraseñas (`internal/config/`)
- `internal/config/config.go`: añadir struct `WebConfig` en `Config` (`enabled`, `addr`, `username`, `password_hash`, `allowed_hosts`, `trust_proxy`, `session_ttl_hours`) con defaults y overrides por variables de entorno (`ORBIX_WEB_ENABLED`, `ORBIX_WEB_ADDR`, `ORBIX_WEB_USERNAME`, `ORBIX_WEB_PASSWORD_HASH`, `ORBIX_WEB_PASSWORD`, `ORBIX_WEB_ALLOWED_HOSTS`, `ORBIX_WEB_TRUST_PROXY`).
- `internal/config/password.go`: `HashPassword`, `VerifyPassword`, validación de longitud mínima (10 caracteres).
- Tests unitarios en `internal/config/config_test.go`.

### 2. CLI de configuración (`cmd/orbix/cmd_web.go`)
- `orbix web status`: muestra estado, dirección, usuario, si hay contraseña configurada y `allowed_hosts`.
- `orbix web configure [--enable|--disable] [--addr ...] [--username ...] [--allowed-hosts ...] [--trust-proxy=true|false] [--session-ttl-hours N]`: actualiza `config.json`.
- `orbix web set-password [--username admin] [--password-stdin]`: solicita contraseña de forma interactiva (o por stdin para automatización), genera hash PBKDF2 y lo guarda en `config.json` (`0600`) sin imprimir nunca la contraseña ni el hash.
- `orbix web enable` / `orbix web disable`: atajos rápidos.

### 3. Assets embebidos y servidor web (`internal/webui/`, `internal/api/`)
- `internal/webui/embed.go` + `internal/webui/dist/.gitkeep`: `//go:embed all:dist` con detección automática de bundle compilado y página fallback informativa si se compiló sin `npm run build`.
- `internal/api/web_auth.go`: gestor de sesiones, rate limiter por IP, middleware de cabeceras de seguridad, host allowlist, CSRF/Origin guard, endpoints `/api/web/auth/{session,login,logout}`.
- `internal/api/web_server.go`: router Chi montando `/api/web/auth/*`, `/api/v1/*` (autenticado por cookie + CSRF), y SPA estática con fallback a `index.html` y caché inmutable para `/assets/*`.
- Refactor mínimo en `internal/api/server.go` para compartir `registerV1Routes(r chi.Router)`.
- Tests de integración completos en `internal/api/web_server_test.go` (login OK/fail, rate limit 429, cookie flags con/sin `X-Forwarded-Proto: https`, CSRF requerido en mutaciones, Host allowlist, acceso a `/api/v1/system/info`, SSE logs, logout, SPA fallback).

### 4. Integración en el daemon (`cmd/orbixd/main.go`)
- Flags `--web-enabled`, `--web-addr`, `--web-allowed-hosts`.
- Validación fail-closed de credenciales web antes de abrir el listener.
- Arranque y apagado limpio del `webSrv` junto a `httpSrv` y `webhookSrv`.

### 5. Frontend dual Desktop / Web (`cmd/orbix-desktop/frontend/`)
- `src/lib/orbix.ts`:
  - Detectar modo (`isDesktopMode()` vs `isWebMode()`).
  - Implementar `WebBridge` sobre `fetch` (`credentials: "same-origin"`) con inyección automática de `X-Orbix-CSRF`, gestión de sesión (`getWebSession`, `loginWeb`, `logoutWeb`, callback `onUnauthorized`) y logs en vivo mediante `EventSource` contra `/api/v1/apps/{id}/logs?tail=...&follow=true`.
- `src/views/LoginView.tsx`: pantalla de inicio de sesión limpia (modo oscuro/claro coherente con el diseño actual) para modo web.
- `src/App.tsx`:
  - En modo web, comprobar sesión al arrancar; mostrar `LoginView` si no autenticado; mostrar botón de cierre de sesión y badge de modo Web en el sidebar.
- `src/views/DashboardAndApps.tsx` y `src/views/InfraAndSettings.tsx`:
  - Ocultar el botón nativo de explorar carpetas (`SelectDirectory`) en modo web (manteniendo el input de ruta en el servidor).
  - Adaptar `Server Settings` en modo web (ocultar reconexión local de Wails y `RestartDesktop`; mostrar estado de sesión web, usuario actual y botón de Logout).
- `scripts/sync-webui.mjs` + `package.json`: tras `vite build`, sincronizar `dist/` hacia `internal/webui/dist/`.
- `.gitignore`: ignorar `internal/webui/dist/*` excepto `!internal/webui/dist/.gitkeep`.

### 6. Build, CI/CD y Documentación VPS
- Actualizar `.github/workflows/release.yml` (instalar Node 22 y compilar frontend en `build-linux` antes de `go build ./cmd/orbixd`) e `installers/windows/build-release.ps1` (compilar frontend antes de `orbixd.exe`).
- Actualizar `docs/guides/UBUNTU.md` con guía paso a paso para habilitar el panel web en un VPS Ubuntu detrás de Caddy, Nginx o Cloudflare Tunnel.
- Actualizar `docs/PROGRESS.md` y `docs/architecture/SECURITY.md`.

## Verificación
1. `go test -race ./...` en el módulo raíz y `go test ./...` en `cmd/orbix-desktop`.
2. `npm run build` en `cmd/orbix-desktop/frontend` (verifica TypeScript `tsc --noEmit`, Vite build y sincronización a `internal/webui/dist`).
3. `go build ./cmd/orbixd` y `go build ./cmd/orbix`.
4. Prueba en vivo real con `orbix init`, `orbix web set-password`, `orbix web enable`, arranque de `orbixd serve` y comprobación HTTP/HTTPS-proxy (login, cookie HttpOnly, CSRF, listado de apps, SPA embebida, logout).
