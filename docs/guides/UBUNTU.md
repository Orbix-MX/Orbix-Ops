# Guía de Instalación y Uso en Ubuntu — Orbix Deploy

Para desplegar aplicaciones Node.js, instala Node.js y npm en el host y comprueba que el servicio systemd los encuentre con `orbix runtimes inspect node`. La sesión interactiva puede usar un PATH distinto al del servicio. Consulta el [ejemplo de despliegue](../../README.md#nodejs-with-npm).

Esta guía cubre la instalación de **Orbix Deploy** en Ubuntu (AMD64 y ARM64), cómo usar la interfaz gráfica (`orbix-desktop`) desde Ubuntu Desktop o de forma remota vía túnel SSH, y cómo crear, desplegar y operar aplicaciones mediante el CLI `orbix`.

---

## 1. Instalación del daemon (`orbixd`) y CLI (`orbix`)

### Opción A (Recomendada): Un comando vía `curl` (instala o actualiza)

1. Asegura prerrequisitos (`git` y `curl`):
```bash
sudo apt-get update && sudo apt-get install -y git curl ca-certificates
```

2. Instala o actualiza la última versión estable (verifica `SHA256SUMS.txt` automáticamente y conserva `/var/lib/orbix`):
```bash
curl -sSL https://deploy.orbixmx.com/install.sh | sudo sh
```

*(Para canal beta/prerelease usa `curl -sSL https://deploy.orbixmx.com/install.sh | sudo sh -s -- --prerelease`, o fija versión con `--version v0.4.0-beta.4`.)*

### Opción B: Descarga manual desde GitHub Releases (sin instalar Go)

1. Instalar prerrequisitos:
```bash
sudo apt-get update && sudo apt-get install -y git curl ca-certificates
```

2. Definir la versión a instalar y detectar arquitectura (`amd64` o `arm64`):
```bash
VERSION="0.2.1"
ARCH=$(dpkg --print-architecture)
```

3. Descargar el paquete y verificar su integridad con `SHA256SUMS.txt`:
```bash
curl -fsSLO "https://github.com/Orbix-MX/Orbix-Ops/releases/download/v${VERSION}/orbix-deploy-${VERSION}-linux-${ARCH}.tar.gz"
curl -fsSLO "https://github.com/Orbix-MX/Orbix-Ops/releases/download/v${VERSION}/SHA256SUMS.txt"
sha256sum --ignore-missing -c SHA256SUMS.txt
```

4. Extraer e instalar binarios y servicio `systemd`:
```bash
tar -xzf "orbix-deploy-${VERSION}-linux-${ARCH}.tar.gz"
cd "orbix-deploy-${VERSION}-linux-${ARCH}"
sudo bash ./install.sh .
```

5. Verificar estado del daemon:
```bash
systemctl status orbixd
sudo -u orbix ORBIX_DATA_DIR=/var/lib/orbix orbix status
```

#### Acceso directo al CLI `orbix` con tu usuario
Para ejecutar `orbix` sin anteponer `sudo -u orbix`:
```bash
sudo usermod -aG orbix "$USER"
```
Cierra y vuelve a abrir tu sesión SSH/terminal y añade a `~/.bashrc`:
```bash
export ORBIX_DATA_DIR=/var/lib/orbix
```

### Opción C: Compilar desde código fuente (incluyendo Web UI embebida)
```bash
git clone https://github.com/Orbix-MX/Orbix-Ops.git
cd Orbix-Ops
(cd cmd/orbix-desktop/frontend && npm ci && npm run build)
go build -o bin/orbixd ./cmd/orbixd
go build -o bin/orbix ./cmd/orbix
sudo bash installers/linux/install.sh ./bin
```

---

## 2. Habilitar el Panel Web en un VPS (HTTPS con Caddy, Nginx o Cloudflare Tunnel)

`orbixd` incluye el mismo panel React de `orbix-desktop` embebido en el binario, deshabilitado por defecto para mantener intacto el aislamiento del Admin API (`127.0.0.1:9090`).

### Paso 1: Crear credenciales y habilitar el listener web
```bash
sudo -u orbix ORBIX_DATA_DIR=/var/lib/orbix orbix web set-password --username admin
sudo -u orbix ORBIX_DATA_DIR=/var/lib/orbix orbix web configure \
  --enable \
  --addr 127.0.0.1:9092 \
  --allowed-hosts panel.tudominio.com
sudo systemctl restart orbixd
```
> **Seguridad:** la contraseña se guarda en `/var/lib/orbix/config.json` (`0600`) como hash `PBKDF2-HMAC-SHA256` (600,000 iteraciones). El inicio de sesión usa cookies `HttpOnly; Secure; SameSite=Strict`, token CSRF `X-Orbix-CSRF`, validación de `Origin`/`Host` y límite de 5 intentos fallidos cada 15 minutos por IP.

Verifica el estado:
```bash
sudo -u orbix ORBIX_DATA_DIR=/var/lib/orbix orbix web status
```

### Paso 2: Exponer el panel con HTTPS

#### Alternativa 1 (Recomendada): Reverse proxy con Caddy en el VPS
Instala Caddy en el VPS (`/etc/caddy/Caddyfile`):
```caddyfile
panel.tudominio.com {
    reverse_proxy 127.0.0.1:9092 {
        flush_interval -1
    }
}
```
*(El parámetro `flush_interval -1` asegura streaming instantáneo en **Live Logs** vía SSE.)*

#### Alternativa 2: Reverse proxy con Nginx + Certbot
```nginx
server {
    listen 443 ssl http2;
    server_name panel.tudominio.com;

    ssl_certificate     /etc/letsencrypt/live/panel.tudominio.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/panel.tudominio.com/privkey.pem;

    location / {
        proxy_pass http://127.0.0.1:9092;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header Connection "";
        proxy_buffering off;
        proxy_read_timeout 3600s;
    }
}
```

#### Alternativa 3: Cloudflare Tunnel (sin abrir puertos en el firewall del VPS)
Apunta el hostname `panel.tudominio.com` en tu túnel hacia `http://127.0.0.1:9092`.

> **Variables de entorno opcionales** (útil para automatización en `systemd` drop-in):
> `ORBIX_WEB_ENABLED=true`, `ORBIX_WEB_ADDR=127.0.0.1:9092`, `ORBIX_WEB_USERNAME=admin`, `ORBIX_WEB_PASSWORD_HASH=...` (o `ORBIX_WEB_PASSWORD`), `ORBIX_WEB_ALLOWED_HOSTS=panel.tudominio.com`, `ORBIX_WEB_TRUST_PROXY=true`.

---

## 3. Crear y desplegar una aplicación

### Paso 1: Registrar la aplicación

**Desde un repositorio Git (GitHub / Azure DevOps):**
```bash
orbix apps create \
  --name mi-app \
  --repo https://github.com/org/repo \
  --branch main \
  --runtime auto \
  --health-path /health
```

Si el repositorio es privado, guarda el PAT cifrado por aplicación:
```bash
orbix apps set-git-token mi-app "<TU_GIT_PAT>"
```

**Desde una carpeta local del servidor (sin Git):**
```bash
orbix apps create \
  --name mi-app \
  --local-path /srv/mi-app \
  --runtime auto \
  --health-path /health
```
> **Permisos:** `orbixd` corre bajo el usuario de sistema `orbix`, por lo que necesita permiso de lectura sobre la carpeta local (evita carpetas `0700` como `/root` o `/home/<usuario>` sin acceso para el grupo `orbix`).

Flags opcionales útiles en `orbix apps create`:
- `--runtime`: `auto` (detecta Python/Go), `python` o `go`
- `--runtime-version`: versión fija (ej. `3.12`)
- `--working-dir`: subdirectorio relativo dentro del proyecto
- `--install-cmd`, `--build-cmd`, `--start-cmd`: comandos personalizados si no usas `orbix.yaml`
- `--port`: puerto interno fijo (`0` asigna uno automáticamente en la variable `PORT`)
- `--strategy`: `blue-green` (por defecto) o `recreate`
- `--auto-deploy`: habilita despliegues automáticos por webhook (solo apps `git`)

### Paso 2: Variables de entorno y secretos (opcional)
```bash
orbix env set mi-app APP_ENV=production
orbix secrets set mi-app API_KEY="tu-secreto-aqui"
orbix env list mi-app
```

### Paso 3: Desplegar
```bash
orbix deploy mi-app
```

### Paso 4: Inspeccionar, ver logs y métricas
```bash
orbix apps list
orbix apps inspect mi-app
orbix logs mi-app --follow
orbix metrics mi-app
```

### Paso 5: Exponer con dominio HTTPS (opcional)
- **Cloudflare Tunnel** (configurado previamente con `orbix tunnel setup`):
  ```bash
  orbix domains add mi-app app.tudominio.com
  ```
- **Direct HTTPS (Let's Encrypt con GoDaddy o DNS externo)** — requiere puertos `80`/`443` abiertos:
  ```bash
  orbix domains add mi-app app.tudominio.com --mode direct_https
  ```
- **Nginx que ya corre en el VPS (`:80`/`:443`)** — ver [Usar el Nginx existente del VPS](#usar-el-nginx-existente-del-vps-nginx_https):
  ```bash
  orbix domains add mi-app app.tudominio.com --mode nginx_https
  ```
- **Solo local en Caddy (`127.0.0.1:20180`)**:
  ```bash
  orbix domains add mi-app mi-app.local --mode local_only
  ```

### Usar el Nginx existente del VPS (`nginx_https`)
Si Nginx ya ocupa `:80`/`:443` (otros sitios, o el propio panel web), Orbix no levanta Caddy en esos puertos: genera un vhost por dominio que Nginx sirve y reenvía al edge interno de Caddy (`127.0.0.1:20180`). Los deploys blue-green no recargan Nginx.

**1. Bootstrap único (SSH, como root).** Requiere `nginx` activo, `python3` y que `nginx -t` pase. Ejecútalo desde la carpeta extraída del tarball de Linux de la release, tras verificarlo con `SHA256SUMS.txt` (incluye `setup-nginx-bridge.sh` y `nginx-bridge/`; en el código fuente están en `installers/linux/`). En versiones posteriores a v0.4.0-beta.1, el auto-update también deja el script y los archivos del puente en `/var/lib/orbix/updates/staged/<versión>/`, y el script los encuentra ahí. Esa carpeta pertenece al usuario `orbix`, así que ejecutarla como root tiene la misma confianza que el `install.sh` del auto-update; si sospechas que `orbixd` está comprometido, usa el tarball verificado.
```bash
sudo bash setup-nginx-bridge.sh --dry-run
```
```bash
sudo bash setup-nginx-bridge.sh
```
El script guarda una copia de `nginx -T`, crea `/var/lib/orbix/nginx/{sites,acme}` y `/etc/nginx/orbix-sites` (vhosts validados y publicados por el helper root; Nginx solo lee esta carpeta), instala el include al **final** del orden de carga (`/etc/nginx/sites-enabled/zz-orbix-managed` o `conf.d/zz-orbix-managed.conf`), el helper `/usr/local/libexec/orbix-nginx-reload` y las unidades `orbix-nginx-reload.path`/`.service`, y escribe las rutas en `config.json`. **No** modifica tus vhosts, **no** activa la integración y deja `orbixd.service` con `NoNewPrivileges=true`.

**2. Activar desde el panel web** (`Settings › Proxy › Nginx`) o desde la CLI:
```bash
orbix proxy nginx configure --enable --tls certbot --certbot-email ops@tudominio.com
```
Modos TLS: `none` (solo HTTP), `certbot` (`certbot certonly --webroot`, HTTP-01; el DNS del dominio debe apuntar al VPS) o `wildcard` (`--wildcard-cert`/`--wildcard-key` dentro de `/etc/letsencrypt/live`, `/etc/letsencrypt/archive` o `/etc/ssl/orbix`).

**3. Agregar dominios** con el modo `External Nginx` en la UI o `--mode nginx_https`. Estado: `orbix proxy status`.

**Qué esperar**
- Un dominio que ya está en un vhost tuyo se rechaza con `409` indicando el archivo que lo declara; no se crea nada.
- Cada cambio valida con `nginx -t` y solo entonces ejecuta `systemctl reload nginx` (graceful). La recarga aplica **toda** la configuración: si tienes un vhost propio roto, Orbix no podrá recargar (lo verás en la tarjeta de Proxy) y si tenías cambios válidos sin recargar, entrarán en vigor.
- Desactivar con dominios `nginx_https` activos devuelve `409` con la lista; quítalos o cambia su modo antes.
- `uninstall.sh` retira el include, el helper y las unidades validando `nginx -t`; conserva vhosts generados y certificados.

### Ciclo de vida y rollback
```bash
orbix restart mi-app
orbix stop mi-app
orbix start mi-app
orbix deployments list mi-app
orbix deployments rollback mi-app
```

---

## 4. Usar la interfaz gráfica de escritorio (`orbix-desktop`)

Los tarballs de Linux incluyen `orbixd` y `orbix`. Para usar el panel gráfico y el *New App Wizard* tienes dos alternativas:

### En Ubuntu Server (headless) — conectar `orbix-desktop.exe` desde Windows por túnel SSH
1. Abre un túnel SSH desde Windows hacia el loopback del Admin API del servidor Ubuntu:
   ```powershell
   ssh -L 19090:127.0.0.1:9090 usuario@IP_DEL_UBUNTU
   ```
2. Copia `/var/lib/orbix/admin.token` a una carpeta local en Windows (p. ej. `C:\Temp\orbix-ubuntu\admin.token`).
3. En `orbix-desktop.exe` → **Server Settings**, configura:
   - **Data Directory**: `C:\Temp\orbix-ubuntu`
   - **Admin API Loopback Address**: `127.0.0.1:19090`

### En Ubuntu Desktop — compilar `orbix-desktop` nativo con Wails v2
1. Instalar dependencias del sistema (en Ubuntu 22.04 usa `libwebkit2gtk-4.0-dev` y omite `-tags webkit2_41`):
   ```bash
   sudo apt-get update && sudo apt-get install -y build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev
   ```
2. Instalar Wails v2 (requiere Go y Node 22):
   ```bash
   go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.2
   ```
3. Compilar frontend y ejecutable:
   ```bash
   cd Orbix-Ops/cmd/orbix-desktop/frontend && npm ci && npm run build
   cd .. && wails build -tags webkit2_41 -s -trimpath -o orbix-desktop
   ```
4. Ejecutar conectado al daemon local:
   ```bash
   ORBIX_DATA_DIR=/var/lib/orbix ./build/bin/orbix-desktop
   ```

---

## 5. Actualizaciones y desinstalación en Ubuntu

### Auto-actualización (modo híbrido seguro)
```bash
orbix update check
orbix update apply --yes
```
Como `orbixd.service` está endurecido con `ProtectSystem=strict`, el daemon descarga, verifica `SHA256SUMS.txt` y extrae los binarios en `/var/lib/orbix/updates/staged/<version>/`, imprimiendo el comando exacto para completar el reemplazo sin tocar datos:
```bash
sudo bash "/var/lib/orbix/updates/staged/<version>/install.sh" "/var/lib/orbix/updates/staged/<version>"
```

### Desinstalar sin borrar datos
```bash
sudo bash uninstall.sh
```
*(Solo añade `--purge` si deseas eliminar definitivamente `/var/lib/orbix`.)*
