# Auditoría de Seguridad al Hostear Sitios y Aplicaciones — Orbix Deploy

**Fecha:** 2026-12-09
**Alcance:** Auditoría estática del código fuente y configuración de despliegue (`cmd/orbixd`, `internal/api`, `internal/config`, `internal/core`, `internal/service`, `internal/adapter/*`, `internal/platform`, `installers/linux`, `installers/windows`, `docs/architecture/SECURITY.md`).

---

## 1. Veredicto general

**Nivel actual:**
- **Medio-Bajo** para exposición pública en producción (especialmente en **Windows**).
- **Medio** para uso interno o un solo operador con aplicaciones propias confiables en **Linux**.

Orbix Deploy cuenta con una base arquitectónica sólida en el plano de control (loopback estricto, cifrado AES-256-GCM en reposo, webhooks con HMAC en listener aislado, redacción básica de logs y verificación SHA-256 de binarios externos). Sin embargo, al hostear y exponer sitios o aplicaciones hacia Internet existen brechas críticas y altas en aislamiento de procesos, privilegios del servicio en Windows, exposición local de la Caddy Admin API y ausencia de endurecimiento HTTP en el reverse proxy.

> **Nota sobre el modelo de amenaza:** Como documenta `docs/architecture/SECURITY.md`, Orbix Deploy no provee sandboxing tipo contenedor o VM y asume un modelo de un solo administrador con repositorios confiables. Aun bajo ese supuesto, actualmente el compromiso de **una sola** aplicación web pública permite escalar al host completo o al resto de aplicaciones alojadas.

---

## 2. Fortalezas verificadas en el código

- **Aislamiento del plano de control:** `orbixd` exige direcciones loopback para Admin API y Webhook Ingress (`cmd/orbixd/main.go:94-101`), valida la cabecera `Host` contra DNS rebinding y compara el Bearer token de 256 bits en tiempo constante (`internal/api/middleware.go:12-46`).
- **Cifrado de secretos en reposo:** AES-256-GCM con nonces aleatorios (`internal/adapter/secrets/cipher.go:41-59`), KEK protegida con DPAPI en Windows (`internal/adapter/secrets/key_windows.go:45-66`) y archivo `0600` en Linux (`internal/adapter/secrets/key_unix.go:42`). Las lecturas de API no devuelven secretos en texto plano (`internal/service/env_service.go:239-250`).
- **Prevención de secretos en Git y manifiestos:** Se rechazan credenciales embebidas en `repo_url` (`internal/core/application.go:199-201`), `orbix.yaml` rechaza la clave `secrets:` (`internal/core/manifest.go:82-84`) y `cloudflared` recibe su token únicamente por la variable de entorno `TUNNEL_TOKEN` (`internal/adapter/tunnel/manager.go:61-80`).
- **Integridad de binarios externos:** `caddy` y `cloudflared` se descargan con versión y suma SHA-256 fijadas (`internal/adapter/tools/provisioner.go:36-94, 181-184`).
- **Endurecimiento en Linux (`systemd`):** `installers/linux/orbixd.service` ejecuta el daemon con el usuario dedicado no-root `orbix`, `NoNewPrivileges=true`, `PrivateTmp=true` y `ProtectSystem=strict`.
- **Higiene de repositorio y SQL:** No se detectaron secretos hardcodeados en el repositorio; las consultas SQLite usan `sqlc` parametrizado y `VACUUM INTO ?`.

---

## 3. Hallazgos priorizados

### [Crítica] Privilegios `SYSTEM` en Windows, falta de aislamiento entre apps y herencia completa de `os.Environ()`
- **Categoría:** OWASP A05 Security Misconfiguration / Privilege Escalation / Blast Radius
- **Ubicación:**
  - `internal/platform/service_windows.go:127-135`
  - `internal/adapter/process/manager.go:285-290, 472-487`
  - `internal/adapter/runtime/python/python.go:322-343`
  - `internal/adapter/runtime/golang/golang.go:232-247`
- **Evidencia:**
  - `m.CreateService(...)` en Windows no especifica `ServiceStartName`, por lo que Windows SCM ejecuta `orbixd` —y todos sus procesos hijos (apps Python/Go, `caddy`, `cloudflared`)— como **`NT AUTHORITY\SYSTEM`**, contradiciendo `docs/architecture/SECURITY.md:21`.
  - `mergeEnv` y `buildEnvSlice` copian íntegramente `os.Environ()` del daemon hacia cada app y proceso de build (filtrando cualquier variable sensible del entorno del daemon, como `ORBIX_ADMIN_TOKEN`, hacia las apps).
  - En Linux, todas las apps corren bajo el mismo usuario `orbix`, compartiendo acceso de lectura al `DataDir` (`/var/lib/orbix/admin.token`, `master.key`, `orbix.db`) y sin cuotas de CPU/RAM/procesos en Job Objects (`job_windows.go`) ni cgroups (`job_unix.go`).
- **Impacto:** Una vulnerabilidad en cualquier sitio o app hosteada (RCE, LFI, lectura de variables de entorno o dependencia comprometida) otorga control total del servidor en Windows (`SYSTEM`), o en Linux permite leer `admin.token`, `master.key` y `orbix.db` para descifrar secretos de todas las demás apps y controlar el daemon. Además, un pico de memoria o fork-bomb en una app puede derribar todo el servidor.
- **Remediación:**
  1. Reemplazar la herencia completa de `os.Environ()` por una *allowlist* mínima (`PATH`, `SYSTEMROOT`, `TEMP`/`TMP`, `LANG`, `HOME`), excluyendo explícitamente `ORBIX_*` y tokens de infraestructura.
  2. Registrar el servicio de Windows con una cuenta dedicada de mínimo privilegio (p. ej. `NT SERVICE\OrbixDeploy` o cuenta de servicio sin privilegios administrativos).
  3. Configurar límites de memoria y procesos en Win32 Job Objects (`JOB_OBJECT_LIMIT_PROCESS_MEMORY`, `JOB_OBJECT_LIMIT_ACTIVE_PROCESS`) y cgroups en Linux.
  4. Ejecutar las apps bajo cuentas de usuario/tokens distintos del propietario de `orbix.db`, `master.key` y `admin.token`.

---

### [Alta] ACLs NTFS sin restringir en Windows sobre `admin.token`, `master.key.dpapi` y `orbix.db`
- **Categoría:** OWASP A01 Broken Access Control / Local Privilege Escalation
- **Ubicación:**
  - `internal/config/config.go:113-134`
  - `internal/adapter/secrets/key_windows.go:39-41`
  - `installers/windows/orbix-deploy.iss:40-45`
- **Evidencia:**
  - El código usa `os.WriteFile(..., 0o600)` y `os.MkdirAll(..., 0o750)`, pero en Windows Go ignora los permisos POSIX de propietario/grupo/otros.
  - `orbix-deploy.iss` crea `C:\ProgramData\OrbixDeploy` sin directiva `Permissions:`, heredando las ACLs predeterminadas de `C:\ProgramData` (legible por `BUILTIN\Users`).
- **Impacto:** Cualquier usuario local sin privilegios administrativos en Windows puede leer `C:\ProgramData\OrbixDeploy\admin.token`, autenticarse en `127.0.0.1:9090` y ejecutar código arbitrario como `NT AUTHORITY\SYSTEM`.
- **Remediación:** Aplicar DACLs NTFS explícitas (solo `SYSTEM`, `Administrators` y la cuenta del servicio) tanto en `orbix-deploy.iss` como programáticamente en Go con `golang.org/x/sys/windows` (`SetNamedSecurityInfo`) al crear `DataDir`, `admin.token` y `master.key.dpapi`.

---

### [Alta] Caddy Admin API (`127.0.0.1:2019`) sin autenticación y alcanzable desde cualquier app hosteada
- **Categoría:** OWASP A01 Broken Access Control / SSRF Pivoting
- **Ubicación:**
  - `internal/adapter/proxy/caddy/manager.go:23-25, 331-334`
  - `cmd/orbixd/main.go:94-101`
- **Evidencia:**
  - Caddy se configura únicamente con `"admin": {"listen": "127.0.0.1:2019"}`, sin autenticación ni validación de origen.
  - `cfg.CaddyAdminAddr` y `cfg.CaddyProxyAddr` no pasan por `ensureLoopbackBind` en `cmd/orbixd/main.go`, a diferencia de `AdminAddr` y `WebhookAddr`.
- **Impacto:** Cualquier app hosteada (o una SSRF con `POST` en un sitio expuesto) puede enviar una configuración nueva a `http://127.0.0.1:2019/load` para:
  - Secuestrar el tráfico de otros sitios/dominios alojados en el servidor.
  - Exponer la Admin API (`127.0.0.1:9090`) hacia Internet reescribiendo `Host: 127.0.0.1` en `reverse_proxy` (bypasseando `loopbackHostGuard`).
  - Montar un `file_server` de Caddy sobre el disco del host con los permisos del proceso Caddy.
- **Remediación:**
  1. Validar `CaddyAdminAddr` y `CaddyProxyAddr` con `ensureLoopbackBind`.
  2. En Linux, exponer la Admin API de Caddy mediante Unix socket (`unix//run/orbix/caddy-admin.sock`) con permisos `0600` del usuario del daemon (aislado del usuario de las apps).
  3. Activar `enforce_origin: true` con `origins` restringido en la configuración `admin` de Caddy.

---

### [Alta] Reverse proxy (Caddy) sin cabeceras de seguridad HTTP, sin timeouts/límites de cuerpo ni verificación real de TLS
- **Categoría:** OWASP A05 Security Misconfiguration / DoS
- **Ubicación:**
  - `internal/adapter/proxy/caddy/manager.go:265-340`
  - `internal/service/network_service.go:413, 457`
  - `installers/linux/orbixd.service:8-22`
- **Evidencia:**
  - `buildRouteEntry` genera solo `reverse_proxy` con `flush_interval: -1`, sin añadir `Strict-Transport-Security`, `X-Content-Type-Options: nosniff`, `Referrer-Policy`, `X-Frame-Options` ni eliminar `Server`/`X-Powered-By`.
  - Los servidores `orbix_edge` y `orbix_direct_https` no definen `read_header_timeout`, `idle_timeout`, `max_request_body` ni rate limiting. En `direct_https` (GoDaddy/DNS directo) tampoco existe WAF ni ocultación de la IP pública real del servidor.
  - `created.TLSVerified = true` se asigna de forma fija al crear el dominio sin validar el certificado TLS real.
  - En Linux, `orbixd.service` corre como `User=orbix` sin `AmbientCapabilities=CAP_NET_BIND_SERVICE`, impidiendo escuchar en `:443`/`:80` en modo `direct_https` sin elevar privilegios.
- **Remediación:**
  - Agregar un handler `headers` por defecto en Caddy (configurable por app) y suprimir `Server`/`X-Powered-By`.
  - Definir `read_header_timeout`, `idle_timeout` y límite de tamaño de cuerpo en los servidores de Caddy.
  - Verificar realmente el handshake/certificado TLS antes de marcar `TLSVerified = true`.
  - Añadir `AmbientCapabilities=CAP_NET_BIND_SERVICE` y `CapabilityBoundingSet=CAP_NET_BIND_SERVICE` en `orbixd.service` si se usa `direct_https`.

---

### [Media] Superficie pública de Webhooks sin rate limiting, sin `ReadTimeout`/`WriteTimeout` y con oráculo de `appID`
- **Categoría:** OWASP A04 Insecure Design / DoS / Information Disclosure
- **Ubicación:**
  - `internal/api/webhook_server.go:40-148`
  - `internal/service/webhook_service.go:209-248, 398-450`
  - `cmd/orbixd/main.go:241-246`
  - `internal/service/network_service.go:612-632`
- **Evidencia:**
  - No existe rate limiting en `/webhooks/github/{appID}` ni `/webhooks/azure/{appID}`; cada firma inválida inserta una fila nueva en `webhook_events` (crecimiento ilimitado de SQLite y contención de escritura desde Internet).
  - `webhookSrv` solo define `ReadHeaderTimeout` e `IdleTimeout`, sin `ReadTimeout` ni `WriteTimeout`.
  - Se distingue `404` (app inexistente) de `401` (firma inválida), y en Azure DevOps se parsea JSON antes de verificar el token (`400` antes de `401`).
  - Las rutas `/webhooks/*` en `NetworkService.extraRoutes` se mantienen solo en memoria (se pierden al reiniciar `orbixd`) y no contemplan `DirectHTTPS`.
- **Remediación:**
  - Añadir rate limiting por IP/app en `WebhookServer` y evitar persistir indefinidamente intentos rechazados en SQLite.
  - Configurar `ReadTimeout` y `WriteTimeout` en `webhookSrv`.
  - Verificar credenciales antes de parsear el cuerpo en Azure DevOps y devolver `401` uniforme sin revelar si `appID` existe.

---

### [Media] Fuga parcial de secretos en `error_message`/`audit_events` e inyección en `askpass.cmd` en Windows
- **Categoría:** OWASP A02 Cryptographic Failures / A03 Injection
- **Ubicación:**
  - `internal/adapter/git/git.go:96, 125-143`
  - `internal/service/deploy_service.go:174-184`
  - `internal/adapter/logs/manager.go:66-93`
- **Evidencia:**
  - Si `git clone`, `install_cmd` o `build_cmd` fallan emitiendo un secreto por `stderr`, `stageErr.Error()` se guarda sin redactar en `deployments.error_message` y `audit_events.metadata_json`, y se devuelve en respuestas `HTTP 422`.
  - En Windows, `writeEphemeralAskPass` crea un `.cmd` con `echo %ORBIX_GIT_TOKEN%`; metacaracteres de `cmd.exe` (`&`, `|`, `<`, `>`, `^`, `%`) en un PAT son interpretados como operadores de shell.
  - `logs.Manager` solo redacta coincidencias exactas en texto plano de ≥ 4 caracteres (no URL-encoded ni Base64).
- **Remediación:**
  - Pasar `stageErr.Error()` por `s.logMgr.Redact(app.ID, ...)` antes de persistirlo en `deployments` o `audit_events`.
  - Reemplazar `askpass.cmd` en Windows por un subcomando interno del propio binario (`orbixd askpass`) que imprima `os.Getenv("ORBIX_GIT_TOKEN")` sin invocar `cmd.exe`.

---

### [Media] Riesgos en el pipeline de despliegue: `http://` permitido en repos, symlinks en `working_dir` y comandos en `orbix.yaml`
- **Categoría:** OWASP A08 Software and Data Integrity Failures / Path Traversal
- **Ubicación:**
  - `internal/core/application.go:185-203`
  - `internal/service/deploy_service.go:240-246, 570-587`
  - `internal/core/manifest.go:130-142`
- **Evidencia:**
  - `validateRepoURL` permite `http://` sin TLS (vulnerable a MitM del código fuente y robo del PAT en tránsito).
  - `safeResolveWorkDir` valida traversal con `filepath.Abs` + `filepath.Rel`, pero no evalúa symlinks (`filepath.EvalSymlinks`): un repositorio podría contener un symlink apuntando fuera de `releaseDir`.
  - `orbix.yaml` puede inyectar `install_command`/`build_command`/`run.command` (ejecutados vía `sh -c` / `cmd.exe /C`) automáticamente durante un `AutoDeploy` si el administrador no fijó esos campos.
- **Remediación:**
  - Exigir `https://` por defecto en `validateRepoURL`.
  - Resolver symlinks con `filepath.EvalSymlinks` en `safeResolveWorkDir` antes de ejecutar builds o procesos.
  - Agregar opción para deshabilitar la ejecución automática de comandos definidos en `orbix.yaml` sin aprobación explícita.

---

### [Baja] Controles adicionales de defensa en profundidad
1. **Bind de apps en `0.0.0.0`:** Orbix asigna `PORT` pero no impide que una app escuche en `0.0.0.0:<PORT>` en vez de `127.0.0.1:<PORT>` (`internal/service/port_allocator.go:39-71`). Si el firewall no bloquea `18000–29999`, se puede acceder directo a la app saltándose Caddy/TLS/Cloudflare. Pasar `HOST=127.0.0.1` por defecto y documentar/aplicar firewall.
2. **Redirecciones en Healthcheck:** `WaitHealthy` (`internal/service/healthcheck.go:43-45`) sigue redirecciones HTTP por defecto; bloquearlas con `CheckRedirect` (`http.ErrUseLastResponse`) evita redirecciones hacia otros servicios locales o metadata cloud (`169.254.169.254`).
3. **Ruta arbitraria en `POST /api/v1/system/backup`:** `internal/service/system_service.go:115-124` permite escribir el backup SQLite en cualquier ruta accesible para `orbixd`; conviene restringirlo a `DataDir/backups`.
4. **Autodetección de IP vía `api.ipify.org`:** `internal/adapter/dns/godaddy/client.go:117-138` confía en un servicio externo para escribir registros DNS `A`; conviene requerir confirmación explícita de la IP pública.

---

## 4. Roadmap recomendado antes de producción

### Prioridad inmediata (bloqueantes)
- [ ] Configurar cuenta de servicio dedicada de mínimo privilegio en Windows y aplicar ACLs NTFS estrictas en `C:\ProgramData\OrbixDeploy`.
- [ ] Sanitizar `os.Environ()` con *allowlist* en `process/manager.go` y runtimes (`python`, `golang`).
- [ ] Aplicar `ensureLoopbackBind` a Caddy y proteger/aislar la Caddy Admin API (`127.0.0.1:2019`).
- [ ] Añadir cabeceras de seguridad HTTP, timeouts y límites de cuerpo en la configuración generada de Caddy.

### Corto plazo
- [ ] Añadir rate limiting, `ReadTimeout`/`WriteTimeout` y respuestas uniformes en `WebhookServer`.
- [ ] Redactar errores antes de guardar en `deployments`/`audit_events` y sustituir `askpass.cmd` en Windows.
- [ ] Rechazar `http://` en `repo_url`, validar symlinks en `safeResolveWorkDir` y deshabilitar redirects en `WaitHealthy`.

### Para multi-app sensible o terceros
- [ ] Aislar cada app bajo usuarios de SO independientes (o contenedores/microVMs), cuotas de recursos y reglas de firewall.

---

## 5. Alcance no cubierto en esta auditoría
- No se ejecutó escaneo automatizado de dependencias (`govulncheck` en Go ni `npm audit` en `cmd/orbix-desktop/frontend`).
- No se realizaron pruebas dinámicas de penetración contra una instancia en ejecución.
