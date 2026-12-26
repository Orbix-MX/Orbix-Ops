# Protocolo del puente Nginx (`orbixd` ↔ `orbix-nginx-reload`)

Contrato compartido entre el adaptador Go (`internal/adapter/proxy/nginx`) y el helper
privilegiado instalado por `installers/linux/setup-nginx-bridge.sh`. Plan:
`docs/plans/nginx-proxy.md`. Cualquier cambio aquí exige cambiar ambos lados.

## Actores y permisos

| Ruta (defaults; `config.json` → `nginx.*`) | Dueño | Modo | Quién escribe |
|---|---|---|---|
| `/var/lib/orbix/nginx/sites/` (`sites_dir`) | `orbix:orbix` | `0750` | `orbixd` (solo `<hostname>.conf`) |
| `/var/www/orbix-acme/` (`acme_webroot`) | `root:root` | `0755` | `certbot` (vía helper) |
| `/var/lib/orbix/nginx/.reload-request` (`trigger_file`) | `orbix:orbix` | `0640` | `orbixd` |
| `/var/lib/orbix/nginx/.reload-status.json` (`status_file`) | `root:orbix` | `0640` | helper |
| `/etc/nginx/orbix-sites/` (`published_dir`) | `root:root` | `0755` (archivos `0644`) | helper (solo copias validadas) |
| `/usr/local/libexec/orbix-nginx-reload` | `root:root` | `0755` | instalador |
| `/etc/nginx/sites-enabled/zz-orbix-managed` o `/etc/nginx/conf.d/zz-orbix-managed.conf` | `root:root` | `0644` | instalador |

**Nginx nunca lee `sites_dir`.** `sites_dir` es solo el buzón de propuestas de `orbixd`; el
include apunta a `published_dir`, propiedad de root. El helper abre cada propuesta una sola vez
(`O_NOFOLLOW`, solo archivos regulares), valida **esos mismos bytes** y los publica. Así un
usuario `orbix` comprometido no puede cambiar un `.conf` entre la validación y la recarga
(TOCTOU) para inyectar directivas que el master de Nginx ejecutaría como root (p. ej.
`access_log` hacia `/etc/cron.d`). Nginx no necesita ningún permiso sobre `/var/lib/orbix`.

## Disparo

- `reload_mode = systemd_path` (default): `orbixd` escribe el trigger de forma atómica
  (`.reload-request.tmp` → `fsync` → `rename`). `orbix-nginx-reload.path` lo detecta y lanza
  `orbix-nginx-reload.service` (`Type=oneshot`), que ejecuta
  `/usr/local/libexec/orbix-nginx-reload <trigger_file> <status_file>`.
- `reload_mode = sudo`: `orbixd` ejecuta `sudo -n /usr/local/libexec/orbix-nginx-reload <trigger_file> <status_file>`
  con argumentos fijos (requiere quitar `NoNewPrivileges`; no es el default).
- `reload_mode = direct`: igual que `sudo` pero sin `sudo` (tests y hosts donde `orbixd` corre como root).

`orbixd` espera un `status_file` cuyo `request_id` coincida con el del trigger. Timeouts:
`probe` 10 s; `apply` 30 s; `apply` con `issue_certs` no vacío 180 s. Un timeout se reporta como
`bridge helper did not respond within <n>s` (`ErrConflict`). Solo hay una petición en vuelo a la
vez (mutex en el adaptador).

## Trigger (`.reload-request`, JSON UTF-8)

```json
{
  "version": 1,
  "request_id": "6f1c9c1e-6a43-4a43-9a0e-1b7f0f6d2b11",
  "action": "probe",
  "tls_mode": "certbot",
  "certbot_email": "ops@example.com",
  "check_hostnames": ["app.example.com"],
  "issue_certs": ["app.example.com"],
  "wildcard_cert_path": "/etc/letsencrypt/live/example.com/fullchain.pem",
  "wildcard_key_path": "/etc/letsencrypt/live/example.com/privkey.pem"
}
```

- `action`: `probe` | `apply`.
- `check_hostnames`: hostnames que `orbixd` está agregando o regenerando; el helper verifica
  que no existan como `server_name` fuera de `published_dir`.
- `issue_certs`: (solo `apply` y `tls_mode=certbot`) hostnames que necesitan certificado.
- Campos vacíos u omitidos se ignoran. El helper **rechaza** (`status=invalid`) cualquier
  `version` distinta de `1`, `action` desconocida, hostname que no cumpla
  `^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`, email que no cumpla
  `^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,63}$`, o rutas wildcard que tras
  `realpath` no queden dentro de `allowed_cert_dirs`.

El helper **no** confía en el trigger para rutas ni upstream: los lee de
`/etc/orbix/nginx-bridge.json` (`root:root`, `0644`), escrito por el instalador:

```json
{
  "version": 1,
  "sites_dir": "/var/lib/orbix/nginx/sites",
  "published_dir": "/etc/nginx/orbix-sites",
  "acme_webroot": "/var/www/orbix-acme",
  "upstream_addr": "127.0.0.1:20180",
  "allowed_cert_dirs": ["/etc/letsencrypt/live", "/etc/letsencrypt/archive", "/etc/ssl/orbix"],
  "include_file": "/etc/nginx/sites-enabled/zz-orbix-managed"
}
```

### `probe`
1. `nginx -t` (sin recargar). Registra `nginx -v`.
2. Detecta `certbot` en `PATH`.
3. Si `tls_mode=wildcard`, comprueba que ambas rutas existen y son legibles por root.
4. Escribe el status. **No** toca vhosts ni recarga.

### `apply`
1. **Lectura única + lista blanca** de cada `sites_dir/*.conf` (ver "Plantilla canónica"): se
   abre con `O_NOFOLLOW`, se rechazan symlinks y no-regulares, y se valida el buffer leído. Un
   archivo con directivas fuera de la lista → `status=invalid` con `file` y línea; no recarga.
   Después de validar, `sites_dir` no se vuelve a leer.
2. **Colisiones**: `nginx -T`, bloques `server` cuyo archivo de origen (`# configuration file …`)
   esté fuera de `published_dir` y cuyo `server_name` contenga algún `check_hostnames` →
   `status=conflict`, `conflicts=[{hostname,file}]`; no recarga.
3. **Publicación**: copia de seguridad del conjunto publicado actual; escritura de los buffers
   validados en `published_dir` (temporal + `fsync` + `rename`) y borrado de los publicados que
   ya no estén en `sites_dir`.
4. `nginx -t`. Fallo, o cualquier línea `conflicting server name` → restaurar el conjunto
   publicado previo y `status=nginx_test_failed` con stderr recortado (≤ 4 KiB); no recarga.
5. `systemctl reload nginx`. Fallo → restaurar el conjunto previo y `status=reload_failed`.
6. Para cada `issue_certs` sin certificado vigente:
   `certbot certonly --webroot -w <acme_webroot> -d <hostname> --email=<email> --agree-tos --non-interactive --keep-until-expiring`.
   Nunca `--nginx`. Fallo → `status=certbot_failed` (la recarga del paso 5 ya quedó aplicada;
   el vhost HTTP sigue sirviendo).
7. Escribe el status con `certs` para todos los hostnames de `check_hostnames` que tengan
   certificado en `/etc/letsencrypt/live/<hostname>/`.

## Status (`.reload-status.json`, JSON UTF-8, escrito atómicamente)

```json
{
  "version": 1,
  "request_id": "6f1c9c1e-6a43-4a43-9a0e-1b7f0f6d2b11",
  "action": "apply",
  "ok": false,
  "status": "conflict",
  "error": "hostname app.example.com is already served by /etc/nginx/sites-enabled/legacy",
  "conflicts": [{"hostname": "app.example.com", "file": "/etc/nginx/sites-enabled/legacy"}],
  "nginx_version": "1.24.0",
  "certbot_found": true,
  "wildcard_readable": false,
  "certs": {
    "app.example.com": {
      "cert_path": "/etc/letsencrypt/live/app.example.com/fullchain.pem",
      "key_path": "/etc/letsencrypt/live/app.example.com/privkey.pem"
    }
  },
  "reloaded": false,
  "finished_at": "2026-12-25T18:04:05Z"
}
```

`status`: `ok` | `invalid` | `conflict` | `nginx_test_failed` | `reload_failed` | `certbot_failed`.
`ok == (status == "ok")`. `error` es texto para humanos, sin secretos.

Mapeo en `orbixd`: `invalid` → `core.ErrValidation`; el resto de fallos → `core.ErrConflict`
con el `error` del helper.

## Flujo de `EnsureSite` en `orbixd`

1. `core.NormalizeAndValidateHostname`.
2. Guardar copia del `.conf` previo (si existe) en memoria.
3. Renderizar la plantilla:
   - `tls_mode=none`: solo bloque HTTP (proxy).
   - `tls_mode=wildcard`: bloque HTTP (redirect 301 + ACME) y bloque HTTPS con las rutas wildcard.
   - `tls_mode=certbot`: si el último status no trae `certs[hostname]`, primero bloque HTTP
     (proxy + ACME) y `apply` con `issue_certs=[hostname]`; con el certificado reportado,
     renderizar HTTP (redirect + ACME) + HTTPS y hacer un segundo `apply`.
4. Escritura atómica `<hostname>.conf.tmp` → `fsync` → `rename`.
5. `apply` con `check_hostnames=[hostname]`. Si `ok=false` (salvo `certbot_failed`, que deja el
   HTTP activo y reporta el error): restaurar el archivo previo (o borrar el nuevo) y, si el
   status trae `reloaded=true`, lanzar otro `apply` para volver al estado anterior. Devolver el error.

`RemoveSite`: borrar `<hostname>.conf` y `apply` con `check_hostnames=[]`. Nunca borra certificados.

## Plantilla canónica (lista blanca)

Directivas permitidas dentro de `sites_dir/*.conf` (el helper rechaza cualquier otra, y
cualquier `include`):

`server`, `listen`, `server_name`, `location`, `root`, `return`, `proxy_pass`,
`proxy_http_version`, `proxy_set_header`, `proxy_buffering`, `proxy_request_buffering`,
`proxy_read_timeout`, `proxy_send_timeout`, `client_max_body_size`, `ssl_certificate`,
`ssl_certificate_key`, `ssl_protocols`, `ssl_prefer_server_ciphers`.

Restricciones:
- `listen` solo con estas formas exactas: `listen 80;`, `listen [::]:80;`, `listen 443 ssl;`,
  `listen [::]:443 ssl;`.
- `server_name` con exactamente un hostname (el mismo que el nombre del archivo sin `.conf`).
- `location` solo `^~ /.well-known/acme-challenge/` y `/`.
- `root` solo `<acme_webroot>`.
- `proxy_pass` solo `http://<upstream_addr>` (`upstream_addr` de `/etc/orbix/nginx-bridge.json`).
- `ssl_certificate*` solo rutas dentro de `allowed_cert_dirs`.

Ejemplo (`tls_mode=certbot`, certificado ya emitido; `tls_mode=none` es solo el primer bloque con
la `location /` de proxy en lugar del redirect):

```nginx
# Managed by Orbix Deploy. Do not edit: changes are overwritten.
server {
    listen 80;
    listen [::]:80;
    server_name app.example.com;

    location ^~ /.well-known/acme-challenge/ {
        root /var/www/orbix-acme;
    }

    location / {
        return 301 https://$host$request_uri;
    }
}

server {
    listen 443 ssl;
    listen [::]:443 ssl;
    server_name app.example.com;

    ssl_certificate     /etc/letsencrypt/live/app.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/app.example.com/privkey.pem;
    ssl_protocols TLSv1.2 TLSv1.3;

    client_max_body_size 100m;

    location / {
        proxy_pass http://127.0.0.1:20180;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade_orbix;
        proxy_buffering off;
        proxy_request_buffering off;
        proxy_read_timeout 3600s;
        proxy_send_timeout 3600s;
    }
}
```

`$connection_upgrade_orbix` lo define una sola vez el include del instalador (fuera de `sites_dir`):

```nginx
map $http_upgrade $connection_upgrade_orbix {
    default upgrade;
    ''      close;
}
include /etc/nginx/orbix-sites/*.conf;
```
