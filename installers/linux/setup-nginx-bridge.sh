#!/usr/bin/env bash
set -euo pipefail

# Orbix Deploy Linux Nginx Bridge Bootstrap (idempotent, run once with sudo)
#
# Sets up the least-privilege Nginx bridge described in:
#   - docs/architecture/nginx-bridge-protocol.md
#   - docs/plans/nginx-proxy.md
#
# Security boundary (TOCTOU prevention):
#   orbixd writes candidate vhosts to <data_dir>/nginx/sites/ (orbix:orbix 0750).
#   The privileged helper validates each file once (O_NOFOLLOW) and publishes the
#   exact validated bytes atomically into /etc/nginx/orbix-sites (root:root 0755,
#   files 0644). Nginx includes ONLY /etc/nginx/orbix-sites/*.conf and never needs
#   access to /var/lib/orbix.
#
# Never enables the integration (done from Web UI: Settings > Proxy or CLI),
# never modifies orbixd.service (NoNewPrivileges=true stays intact), and never
# edits user-owned Nginx vhosts.

ORBIX_USER="orbix"
ORBIX_GROUP="orbix"
ORBIXD_UNIT="/etc/systemd/system/orbixd.service"
BRIDGE_CONFIG_DIR="/etc/orbix"
BRIDGE_CONFIG_FILE="/etc/orbix/nginx-bridge.json"
PUBLISHED_DIR="/etc/nginx/orbix-sites"
HELPER_DST="/usr/local/libexec/orbix-nginx-reload"
PATH_UNIT_DST="/etc/systemd/system/orbix-nginx-reload.path"
SERVICE_UNIT_DST="/etc/systemd/system/orbix-nginx-reload.service"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BRIDGE_SRC_DIR="${SCRIPT_DIR}/nginx-bridge"
# The self-updater stages release files flat (/var/lib/orbix/updates/staged/<version>/),
# so accept the bridge files next to this script when nginx-bridge/ is absent.
if [[ ! -d "${BRIDGE_SRC_DIR}" && -f "${SCRIPT_DIR}/orbix-nginx-reload" ]]; then
  BRIDGE_SRC_DIR="${SCRIPT_DIR}"
fi

DRY_RUN=false
UNINSTALL_BRIDGE=false
DATA_DIR=""
ALLOWED_CERT_DIRS=()

TEMP_FILES=()
cleanup() {
  local f
  if [[ ${#TEMP_FILES[@]} -gt 0 ]]; then
    for f in "${TEMP_FILES[@]}"; do
      [[ -n "${f}" && -e "${f}" ]] && rm -f "${f}" || true
    done
  fi
}
trap cleanup EXIT

usage() {
  cat <<'EOF'
Usage: sudo bash setup-nginx-bridge.sh [OPTIONS]

Options:
  --dry-run                  Validate prerequisites and print planned actions without changing the system.
  --data-dir <path>          Orbix data directory (default: detected from orbixd.service or /var/lib/orbix).
  --allowed-cert-dir <path>  Additional allowed directory for wildcard certificates (repeatable;
                             appended to defaults: /etc/letsencrypt/live, /etc/ssl/orbix).
  --uninstall-bridge         Remove the Nginx bridge (include, published_dir, systemd units, helper,
                             bridge config) without deleting sites/, certificates, or Orbix data.
  -h, --help                 Show this help message and exit.
EOF
}

log() {
  echo "==> $*"
}

warn() {
  echo "Warning: $*" >&2
}

die() {
  echo "Error: $*" >&2
  exit 1
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --dry-run)
      DRY_RUN=true
      shift
      ;;
    --uninstall-bridge)
      UNINSTALL_BRIDGE=true
      shift
      ;;
    --data-dir)
      [[ $# -ge 2 ]] || die "--data-dir requires a path argument."
      DATA_DIR="$2"
      shift 2
      ;;
    --data-dir=*)
      DATA_DIR="${1#*=}"
      [[ -n "${DATA_DIR}" ]] || die "--data-dir requires a non-empty path."
      shift
      ;;
    --allowed-cert-dir)
      [[ $# -ge 2 ]] || die "--allowed-cert-dir requires a path argument."
      ALLOWED_CERT_DIRS+=("$2")
      shift 2
      ;;
    --allowed-cert-dir=*)
      val="${1#*=}"
      [[ -n "${val}" ]] || die "--allowed-cert-dir requires a non-empty path."
      ALLOWED_CERT_DIRS+=("${val}")
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      die "Unknown flag: $1 (use --help for usage)"
      ;;
  esac
done

if [[ "$(uname -s)" != "Linux" ]]; then
  die "setup-nginx-bridge.sh only runs on Linux."
fi

if [[ "${EUID}" -ne 0 ]]; then
  die "Run this script with sudo or as root."
fi

uninstall_bridge() {
  log "Removing Orbix Nginx bridge..."
  local include_candidates=()
  local published_candidates=()

  if [[ -f "${BRIDGE_CONFIG_FILE}" ]] && command -v python3 >/dev/null 2>&1; then
    local cfg_include=""
    cfg_include="$(python3 - "${BRIDGE_CONFIG_FILE}" <<'PY' 2>/dev/null || true
import json, os, sys
with open(sys.argv[1], "r", encoding="utf-8") as fh:
    data = json.load(fh)
val = data.get("include_file", "")
if isinstance(val, str) and val.startswith("/etc/nginx/") and os.path.basename(val).startswith("zz-orbix-managed"):
    print(val)
PY
)"
    if [[ -n "${cfg_include}" ]]; then
      include_candidates+=("${cfg_include}")
    fi

    local cfg_published=""
    cfg_published="$(python3 - "${BRIDGE_CONFIG_FILE}" <<'PY' 2>/dev/null || true
import json, os, sys
with open(sys.argv[1], "r", encoding="utf-8") as fh:
    data = json.load(fh)
val = data.get("published_dir", "")
if isinstance(val, str):
    norm = os.path.normpath(val)
    if norm.startswith("/etc/nginx/") and norm != "/etc/nginx" and os.path.basename(norm) == "orbix-sites":
        print(norm)
PY
)"
    if [[ -n "${cfg_published}" ]]; then
      published_candidates+=("${cfg_published}")
    fi
  fi

  include_candidates+=(
    "/etc/nginx/sites-enabled/zz-orbix-managed"
    "/etc/nginx/conf.d/zz-orbix-managed.conf"
  )
  published_candidates+=("${PUBLISHED_DIR}")

  if [[ "${DRY_RUN}" == "true" ]]; then
    echo "[dry-run] Would stop/disable orbix-nginx-reload.path and orbix-nginx-reload.service"
    echo "[dry-run] Would remove ${PATH_UNIT_DST}, ${SERVICE_UNIT_DST}, ${HELPER_DST}, ${BRIDGE_CONFIG_FILE}"
    echo "[dry-run] Would remove bridge include file and ${PUBLISHED_DIR} (if present), run nginx -t, and reload nginx"
    echo "[dry-run] Would preserve sites/, certificates, and Orbix data"
    return 0
  fi

  if command -v systemctl >/dev/null 2>&1; then
    systemctl disable --now orbix-nginx-reload.path 2>/dev/null || true
    systemctl stop orbix-nginx-reload.service 2>/dev/null || true
  fi

  rm -f "${PATH_UNIT_DST}" "${SERVICE_UNIT_DST}" "${HELPER_DST}" "${BRIDGE_CONFIG_FILE}"
  rmdir "${BRIDGE_CONFIG_DIR}" 2>/dev/null || true

  if command -v systemctl >/dev/null 2>&1; then
    systemctl daemon-reload
  fi

  local removed_nginx_artifacts=false
  local inc
  for inc in "${include_candidates[@]}"; do
    if [[ -f "${inc}" ]]; then
      log "Removing Nginx include ${inc}..."
      rm -f "${inc}"
      removed_nginx_artifacts=true
    fi
  done

  local pub_dir
  for pub_dir in "${published_candidates[@]}"; do
    if [[ -d "${pub_dir}" && ! -L "${pub_dir}" ]]; then
      log "Removing published Nginx sites directory ${pub_dir}..."
      rm -rf "${pub_dir}"
      removed_nginx_artifacts=true
    fi
  done

  if [[ "${removed_nginx_artifacts}" == "true" ]] && command -v nginx >/dev/null 2>&1; then
    if nginx -t; then
      if command -v systemctl >/dev/null 2>&1 && systemctl is-active --quiet nginx 2>/dev/null; then
        systemctl reload nginx
        log "Nginx reloaded after removing bridge include and published_dir."
      fi
    else
      warn "nginx -t failed after removing Orbix bridge artifacts; Nginx was NOT reloaded. Inspect your Nginx configuration."
    fi
  fi

  log "Orbix Nginx bridge removed. Managed sites/, certificates, and Orbix data were preserved."
}

if [[ "${UNINSTALL_BRIDGE}" == "true" ]]; then
  uninstall_bridge
  exit 0
fi

# --- 1. Prerequisites ---
log "Checking prerequisites..."
command -v nginx >/dev/null 2>&1 || die "nginx is not installed."
command -v python3 >/dev/null 2>&1 || die "python3 is required."
command -v systemctl >/dev/null 2>&1 || die "systemctl is required."
systemctl is-active --quiet nginx || die "nginx service is not active. Start nginx before running this script."
id -u "${ORBIX_USER}" >/dev/null 2>&1 || die "System user '${ORBIX_USER}' does not exist. Install orbixd first (installers/linux/install.sh)."

[[ -f "${BRIDGE_SRC_DIR}/orbix-nginx-reload" ]] || die "Missing helper source: ${BRIDGE_SRC_DIR}/orbix-nginx-reload"
[[ -f "${BRIDGE_SRC_DIR}/orbix-nginx-reload.path" ]] || die "Missing unit source: ${BRIDGE_SRC_DIR}/orbix-nginx-reload.path"
[[ -f "${BRIDGE_SRC_DIR}/orbix-nginx-reload.service" ]] || die "Missing unit source: ${BRIDGE_SRC_DIR}/orbix-nginx-reload.service"

log "Validating existing Nginx configuration (nginx -t) before making any changes..."
if ! nginx -t; then
  die "Existing Nginx configuration failed 'nginx -t'. Fix Nginx errors first; no changes were made."
fi

# --- 2. Detect data_dir, upstream_addr, allowed_cert_dirs ---
detect_data_dir() {
  if [[ -n "${DATA_DIR}" ]]; then
    printf '%s\n' "${DATA_DIR%/}"
    return 0
  fi
  if [[ -f "${ORBIXD_UNIT}" ]]; then
    local detected=""
    detected="$(python3 - "${ORBIXD_UNIT}" <<'PY' 2>/dev/null || true
import re, sys
text = open(sys.argv[1], "r", encoding="utf-8", errors="ignore").read()
m = re.search(r"^\s*Environment=ORBIX_DATA_DIR=(\S+)", text, re.M)
if m:
    print(m.group(1).strip().strip('"').strip("'"))
    sys.exit(0)
m = re.search(r"--data-dir(?:=|\s+)(\S+)", text)
if m:
    print(m.group(1).strip().strip('"').strip("'"))
PY
)"
    if [[ -n "${detected}" ]]; then
      printf '%s\n' "${detected%/}"
      return 0
    fi
  fi
  printf '%s\n' "/var/lib/orbix"
}

DATA_DIR="$(detect_data_dir)"
[[ "${DATA_DIR}" == /* ]] || die "--data-dir must be an absolute path: ${DATA_DIR}"

CONFIG_JSON="${DATA_DIR}/config.json"
NGINX_BASE_DIR="${DATA_DIR}/nginx"
SITES_DIR="${NGINX_BASE_DIR}/sites"
ACME_DIR="/var/www/orbix-acme"  # outside /var/lib/orbix: nginx has no access there (HTTP-01 webroot)
TRIGGER_FILE="${NGINX_BASE_DIR}/.reload-request"
STATUS_FILE="${NGINX_BASE_DIR}/.reload-status.json"
BASELINE_FILE="${NGINX_BASE_DIR}/baseline-nginx-T.txt"

# Build deduplicated allowed_cert_dirs list starting with protocol defaults.
FINAL_ALLOWED_CERT_DIRS=("/etc/letsencrypt/live" "/etc/ssl/orbix")
if [[ ${#ALLOWED_CERT_DIRS[@]} -gt 0 ]]; then
  for extra_dir in "${ALLOWED_CERT_DIRS[@]}"; do
    [[ -n "${extra_dir}" ]] || continue
    [[ "${extra_dir}" == /* ]] || die "--allowed-cert-dir must be an absolute path: ${extra_dir}"
    already=false
    for existing_dir in "${FINAL_ALLOWED_CERT_DIRS[@]}"; do
      if [[ "${existing_dir}" == "${extra_dir}" ]]; then
        already=true
        break
      fi
    done
    if [[ "${already}" == "false" ]]; then
      FINAL_ALLOWED_CERT_DIRS+=("${extra_dir}")
    fi
  done
fi

UPSTREAM_ADDR="127.0.0.1:20180"
if [[ -f "${CONFIG_JSON}" ]]; then
  detected_upstream="$(python3 - "${CONFIG_JSON}" <<'PY' 2>/dev/null || true
import json, sys
with open(sys.argv[1], "r", encoding="utf-8") as fh:
    cfg = json.load(fh)
nginx_cfg = cfg.get("nginx") if isinstance(cfg.get("nginx"), dict) else {}
up = (nginx_cfg.get("upstream_addr") or cfg.get("caddy_proxy_addr") or "").strip()
if up:
    print(up)
PY
)"
  if [[ -n "${detected_upstream}" ]]; then
    UPSTREAM_ADDR="${detected_upstream}"
  fi
fi

# --- 3. Capture current nginx -T & determine include location ---
BEFORE_T="$(mktemp)"
TEMP_FILES+=("${BEFORE_T}")
nginx -T >"${BEFORE_T}" 2>/dev/null || die "Failed to capture 'nginx -T'."

INCLUDE_FILE="$(python3 - "${BEFORE_T}" <<'PY'
import os, re, sys

dump = open(sys.argv[1], "r", encoding="utf-8", errors="replace").read()

# Extract main nginx.conf section (first configuration file section).
lines = dump.splitlines()
main_lines = []
in_main = False
for line in lines:
    if line.startswith("# configuration file "):
        if in_main:
            break
        in_main = True
        continue
    if in_main:
        main_lines.append(line)

# Strip comments and scan include order inside main nginx.conf.
cleaned = []
for line in main_lines:
    idx = line.find("#")
    if idx != -1:
        line = line[:idx]
    cleaned.append(line)
main_text = "\n".join(cleaned)

conf_d_pos = -1
sites_enabled_pos = -1
for m in re.finditer(r"\binclude\s+([^;]+);", main_text):
    target = m.group(1).strip().strip('"').strip("'")
    pos = m.start()
    if "conf.d" in target:
        conf_d_pos = max(conf_d_pos, pos)
    if "sites-enabled" in target:
        sites_enabled_pos = max(sites_enabled_pos, pos)

if sites_enabled_pos != -1 and sites_enabled_pos >= conf_d_pos and os.path.isdir("/etc/nginx/sites-enabled"):
    print("/etc/nginx/sites-enabled/zz-orbix-managed")
elif conf_d_pos != -1 and os.path.isdir("/etc/nginx/conf.d"):
    print("/etc/nginx/conf.d/zz-orbix-managed.conf")
else:
    sys.exit(1)
PY
)" || die "Could not determine standard Nginx include directory (neither sites-enabled/* nor conf.d/* found in nginx.conf)."

log "Resolved bridge configuration:"
echo "  data_dir:          ${DATA_DIR}"
echo "  sites_dir:         ${SITES_DIR}"
echo "  published_dir:     ${PUBLISHED_DIR}"
echo "  acme_webroot:      ${ACME_DIR}"
echo "  upstream_addr:     ${UPSTREAM_ADDR}"
echo "  include_file:      ${INCLUDE_FILE}"
echo "  allowed_cert_dirs: ${FINAL_ALLOWED_CERT_DIRS[*]}"

if [[ "${DRY_RUN}" == "true" ]]; then
  echo ""
  echo "[dry-run] Planned actions (no changes made):"
  echo "  1. Create ${NGINX_BASE_DIR} (0750), ${SITES_DIR} (0750 ${ORBIX_USER}:${ORBIX_GROUP}), ${ACME_DIR} (0755 root:root)"
  echo "  2. Create root-owned ${PUBLISHED_DIR} (0755 root:root)"
  echo "  3. Save baseline nginx -T to ${BASELINE_FILE} (root:root 0600)"
  echo "  4. Write ${BRIDGE_CONFIG_FILE} (root:root 0644)"
  echo "  5. Install ${INCLUDE_FILE} pointing to ${PUBLISHED_DIR}/*.conf (root:root 0644), verify nginx -t and nginx -T load order, reload nginx"
  echo "  6. Install ${HELPER_DST} (root:root 0755) and systemd units (${PATH_UNIT_DST}, ${SERVICE_UNIT_DST})"
  echo "  7. Update 'nginx' key in ${CONFIG_JSON} preserving all other keys and permissions, restart orbixd"
  echo "  8. Trigger initial 'probe' request and verify helper status"
  exit 0
fi

# --- 4. Create directories and save baseline ---
log "Creating bridge directories..."
mkdir -p "${NGINX_BASE_DIR}" "${SITES_DIR}" "${ACME_DIR}" "${PUBLISHED_DIR}"
chown "${ORBIX_USER}:${ORBIX_GROUP}" "${NGINX_BASE_DIR}" "${SITES_DIR}"
chmod 0750 "${NGINX_BASE_DIR}" "${SITES_DIR}"
chown root:root "${ACME_DIR}" "${PUBLISHED_DIR}"
chmod 0755 "${ACME_DIR}" "${PUBLISHED_DIR}"

# Save baseline nginx -T (preserve original pre-bridge baseline on idempotent re-runs).
if [[ ! -f "${INCLUDE_FILE}" || ! -f "${BASELINE_FILE}" ]]; then
  log "Saving baseline nginx -T to ${BASELINE_FILE}..."
  install -o root -g root -m 0600 "${BEFORE_T}" "${BASELINE_FILE}"
else
  log "Preserving existing baseline at ${BASELINE_FILE} (bridge include already present)."
fi

# --- 5. Write /etc/orbix/nginx-bridge.json ---
log "Writing ${BRIDGE_CONFIG_FILE}..."
mkdir -p "${BRIDGE_CONFIG_DIR}"
chown root:root "${BRIDGE_CONFIG_DIR}"
chmod 0755 "${BRIDGE_CONFIG_DIR}"

python3 - "${BRIDGE_CONFIG_FILE}" "${SITES_DIR}" "${PUBLISHED_DIR}" "${ACME_DIR}" "${UPSTREAM_ADDR}" "${INCLUDE_FILE}" "${FINAL_ALLOWED_CERT_DIRS[@]}" <<'PY'
import json, os, sys, tempfile

dst, sites_dir, published_dir, acme_dir, upstream, include_file = sys.argv[1:7]
allowed_dirs = sys.argv[7:]

payload = {
    "version": 1,
    "sites_dir": sites_dir,
    "published_dir": published_dir,
    "acme_webroot": acme_dir,
    "upstream_addr": upstream,
    "allowed_cert_dirs": allowed_dirs,
    "include_file": include_file,
}

parent = os.path.dirname(dst)
fd, tmp = tempfile.mkstemp(prefix=".nginx-bridge.", suffix=".tmp", dir=parent)
try:
    with os.fdopen(fd, "w", encoding="utf-8") as fh:
        json.dump(payload, fh, indent=2)
        fh.write("\n")
        fh.flush()
        os.fsync(fh.fileno())
    os.chmod(tmp, 0o644)
    os.chown(tmp, 0, 0)
    os.replace(tmp, dst)
except Exception:
    try:
        os.unlink(tmp)
    except OSError:
        pass
    raise
PY

# --- 6. Install Nginx include at the end of load order + non-regression verification ---
INCLUDE_BACKUP=""
INCLUDE_EXISTED=false
if [[ -f "${INCLUDE_FILE}" ]]; then
  INCLUDE_EXISTED=true
  INCLUDE_BACKUP="$(mktemp)"
  TEMP_FILES+=("${INCLUDE_BACKUP}")
  cp -a "${INCLUDE_FILE}" "${INCLUDE_BACKUP}"
fi

rollback_include() {
  if [[ "${INCLUDE_EXISTED}" == "true" && -n "${INCLUDE_BACKUP}" && -f "${INCLUDE_BACKUP}" ]]; then
    cp -a "${INCLUDE_BACKUP}" "${INCLUDE_FILE}"
  else
    rm -f "${INCLUDE_FILE}"
  fi
}

log "Installing Nginx include at ${INCLUDE_FILE} (targeting ${PUBLISHED_DIR}/*.conf)..."
INCLUDE_TMP="$(mktemp)"
TEMP_FILES+=("${INCLUDE_TMP}")
cat >"${INCLUDE_TMP}" <<EOF
# Managed by Orbix Deploy (setup-nginx-bridge.sh). Do not edit manually.
map \$http_upgrade \$connection_upgrade_orbix {
    default upgrade;
    ''      close;
}
include ${PUBLISHED_DIR}/*.conf;
EOF
install -o root -g root -m 0644 "${INCLUDE_TMP}" "${INCLUDE_FILE}"

log "Validating Nginx configuration and verifying load-order non-regression..."
if ! nginx -t; then
  rollback_include
  die "'nginx -t' failed after installing ${INCLUDE_FILE}. Include removed; Nginx was NOT reloaded."
fi

AFTER_T="$(mktemp)"
TEMP_FILES+=("${AFTER_T}")
if ! nginx -T >"${AFTER_T}" 2>/dev/null; then
  rollback_include
  die "'nginx -T' failed after installing ${INCLUDE_FILE}. Include removed; Nginx was NOT reloaded."
fi

if ! python3 - "${BEFORE_T}" "${AFTER_T}" "${INCLUDE_FILE}" "${PUBLISHED_DIR}" <<'PY'
import os, re, sys

before_path, after_path, include_file, published_dir = sys.argv[1:5]
pub_real = os.path.realpath(published_dir)
include_real = os.path.realpath(include_file)


def is_in_published(path: str) -> bool:
    try:
        rp = os.path.realpath(path)
        return os.path.commonpath([rp, pub_real]) == pub_real and rp != pub_real
    except ValueError:
        return False


def parse_dump(path: str):
    """Return (section_files, list of (file_path, [listen_endpoints]))."""
    text = open(path, "r", encoding="utf-8", errors="replace").read()
    sections = []
    cur_file = None
    cur_lines = []
    for line in text.splitlines():
        m = re.match(r"^# configuration file (.+):\s*$", line)
        if m:
            if cur_file is not None:
                sections.append((cur_file, "\n".join(cur_lines)))
            cur_file = m.group(1).strip()
            cur_lines = []
        elif cur_file is not None:
            cur_lines.append(line)
    if cur_file is not None:
        sections.append((cur_file, "\n".join(cur_lines)))

    servers = []
    files = [f for f, _ in sections]

    for file_path, content in sections:
        i = 0
        n = len(content)
        stack = []
        words = []
        cur_listens = None

        while i < n:
            ch = content[i]
            if ch in " \t\r\n":
                i += 1
                continue
            if ch == "#":
                while i < n and content[i] != "\n":
                    i += 1
                continue
            if ch == "{":
                bname = words[0] if words else ""
                stack.append(bname)
                if bname == "server" and cur_listens is None:
                    cur_listens = []
                words = []
                i += 1
                continue
            if ch == "}":
                popped = stack.pop() if stack else ""
                if popped == "server" and "server" not in stack and cur_listens is not None:
                    servers.append((file_path, list(cur_listens)))
                    cur_listens = None
                words = []
                i += 1
                continue
            if ch == ";":
                if cur_listens is not None and len(words) >= 2 and words[0] == "listen":
                    cur_listens.append(words[1])
                words = []
                i += 1
                continue
            if ch in ("'", '"'):
                q = ch
                i += 1
                buf = []
                while i < n:
                    c = content[i]
                    if c == "\\" and i + 1 < n:
                        buf.append(content[i + 1])
                        i += 2
                        continue
                    if c == q:
                        i += 1
                        break
                    buf.append(c)
                    i += 1
                words.append("".join(buf))
                continue
            buf = []
            while i < n and content[i] not in " \t\r\n{};#":
                buf.append(content[i])
                i += 1
            words.append("".join(buf))

    return files, servers


def first_server_per_listen(servers):
    first = {}
    for idx, (fpath, listens) in enumerate(servers):
        for ep in listens:
            if ep not in first:
                first[ep] = (os.path.realpath(fpath), idx)
    return first


before_files, before_servers = parse_dump(before_path)
after_files, after_servers = parse_dump(after_path)

# 1. Confirm Nginx actually loaded the include file.
after_real_files = [os.path.realpath(f) for f in after_files]
if include_real not in after_real_files:
    sys.stderr.write(f"Verification failed: {include_file} was not loaded by nginx -T.\n")
    sys.exit(1)

# 2. Confirm include_file itself defines zero server blocks.
for fpath, _ in after_servers:
    if os.path.realpath(fpath) == include_real:
        sys.stderr.write(f"Verification failed: {include_file} unexpectedly defines a server block.\n")
        sys.exit(1)

# 3. Confirm include_file appears after all user server blocks in file load order.
include_file_idx = after_real_files.index(include_real)
for fpath, _ in after_servers:
    rp = os.path.realpath(fpath)
    if is_in_published(fpath):
        continue
    if rp in after_real_files and after_real_files.index(rp) > include_file_idx:
        sys.stderr.write(
            f"Verification failed: user server block in {fpath} loads AFTER {include_file}.\n"
        )
        sys.exit(1)

# 4. Confirm non-Orbix server blocks did not change order or count.
before_user = [(os.path.realpath(f), ls) for f, ls in before_servers if not is_in_published(f)]
after_user = [(os.path.realpath(f), ls) for f, ls in after_servers if not is_in_published(f)]
if before_user != after_user:
    sys.stderr.write("Verification failed: existing user server blocks changed between before/after.\n")
    sys.exit(1)

# 5. If published_dir has no .conf files, total server count must be unchanged.
has_orbix_sites = any(name.endswith(".conf") for name in os.listdir(published_dir))
if not has_orbix_sites and len(after_servers) != len(before_servers):
    sys.stderr.write("Verification failed: include added unexpected server blocks with empty published_dir.\n")
    sys.exit(1)

# 6. Confirm first server for every existing listen endpoint is unchanged and non-Orbix.
before_first = first_server_per_listen(before_servers)
after_first = first_server_per_listen(after_servers)
for ep, orig in before_first.items():
    if after_first.get(ep) != orig:
        sys.stderr.write(
            f"Verification failed: default (first) server for listen '{ep}' changed from {orig} to {after_first.get(ep)}.\n"
        )
        sys.exit(1)
PY
then
  rollback_include
  die "Load-order non-regression check failed. ${INCLUDE_FILE} was reverted; Nginx was NOT reloaded."
fi

log "Reloading Nginx to activate bridge include..."
systemctl reload nginx

# --- 7. Install privileged helper and systemd path/service units ---
log "Installing privileged helper ${HELPER_DST}..."
mkdir -p "$(dirname "${HELPER_DST}")"
install -o root -g root -m 0755 "${BRIDGE_SRC_DIR}/orbix-nginx-reload" "${HELPER_DST}"

log "Installing systemd units (${PATH_UNIT_DST}, ${SERVICE_UNIT_DST})..."
python3 - "${BRIDGE_SRC_DIR}/orbix-nginx-reload.path" "${PATH_UNIT_DST}" "${TRIGGER_FILE}" <<'PY'
import os, sys, tempfile
src, dst, trigger_file = sys.argv[1:4]
text = open(src, "r", encoding="utf-8").read()
text = text.replace("/var/lib/orbix/nginx/.reload-request", trigger_file)
fd, tmp = tempfile.mkstemp(prefix=".orbix-path.", dir=os.path.dirname(dst))
try:
    with os.fdopen(fd, "w", encoding="utf-8", newline="\n") as fh:
        fh.write(text)
    os.chmod(tmp, 0o644)
    os.chown(tmp, 0, 0)
    os.replace(tmp, dst)
except Exception:
    os.unlink(tmp)
    raise
PY

python3 - "${BRIDGE_SRC_DIR}/orbix-nginx-reload.service" "${SERVICE_UNIT_DST}" "${TRIGGER_FILE}" "${STATUS_FILE}" <<'PY'
import os, sys, tempfile
src, dst, trigger_file, status_file = sys.argv[1:5]
text = open(src, "r", encoding="utf-8").read()
text = text.replace("/var/lib/orbix/nginx/.reload-request", trigger_file)
text = text.replace("/var/lib/orbix/nginx/.reload-status.json", status_file)
fd, tmp = tempfile.mkstemp(prefix=".orbix-svc.", dir=os.path.dirname(dst))
try:
    with os.fdopen(fd, "w", encoding="utf-8", newline="\n") as fh:
        fh.write(text)
    os.chmod(tmp, 0o644)
    os.chown(tmp, 0, 0)
    os.replace(tmp, dst)
except Exception:
    os.unlink(tmp)
    raise
PY

systemctl daemon-reload
systemctl enable --now orbix-nginx-reload.path

# --- 8. Update config.json (only `nginx` key, preserving all other keys & permissions) ---
log "Updating 'nginx' section in ${CONFIG_JSON}..."
python3 - "${CONFIG_JSON}" "${SITES_DIR}" "${ACME_DIR}" "${TRIGGER_FILE}" "${STATUS_FILE}" "${ORBIX_USER}" "${ORBIX_GROUP}" "${FINAL_ALLOWED_CERT_DIRS[@]}" <<'PY'
import grp, json, os, pwd, stat, sys, tempfile

cfg_path, sites_dir, acme_dir, trigger_file, status_file, orbix_user, orbix_group = sys.argv[1:8]
allowed_dirs = sys.argv[8:]

existing_mode = 0o600
existing_uid = pwd.getpwnam(orbix_user).pw_uid
existing_gid = grp.getgrnam(orbix_group).gr_gid

data = {}
if os.path.exists(cfg_path):
    st = os.stat(cfg_path)
    existing_mode = stat.S_IMODE(st.st_mode)
    existing_uid = st.st_uid
    existing_gid = st.st_gid
    with open(cfg_path, "r", encoding="utf-8") as fh:
        loaded = json.load(fh)
    if not isinstance(loaded, dict):
        raise SystemExit(f"{cfg_path} must contain a JSON object")
    data = loaded

prev_nginx = data.get("nginx") if isinstance(data.get("nginx"), dict) else {}
new_nginx = {
    "sites_dir": sites_dir,
    "acme_webroot": acme_dir,
    "reload_mode": "systemd_path",
    "trigger_file": trigger_file,
    "status_file": status_file,
    "allowed_cert_dirs": allowed_dirs,
}
if isinstance(prev_nginx.get("upstream_addr"), str) and prev_nginx["upstream_addr"].strip():
    new_nginx["upstream_addr"] = prev_nginx["upstream_addr"].strip()

data["nginx"] = new_nginx

parent = os.path.dirname(os.path.abspath(cfg_path))
os.makedirs(parent, exist_ok=True)
fd, tmp = tempfile.mkstemp(prefix=".config.", suffix=".tmp", dir=parent)
try:
    with os.fdopen(fd, "w", encoding="utf-8", newline="\n") as fh:
        json.dump(data, fh, indent=2)
        fh.write("\n")
        fh.flush()
        os.fsync(fh.fileno())
    os.chmod(tmp, existing_mode)
    os.chown(tmp, existing_uid, existing_gid)
    os.replace(tmp, cfg_path)
except Exception:
    try:
        os.unlink(tmp)
    except OSError:
        pass
    raise
PY

if systemctl list-unit-files orbixd.service >/dev/null 2>&1 && systemctl is-active --quiet orbixd 2>/dev/null; then
  log "Restarting orbixd to pick up updated nginx bridge paths..."
  systemctl restart orbixd
else
  warn "orbixd service is not currently active; start it with 'systemctl start orbixd' when ready."
fi

# --- 9. Initial probe through systemd path unit ---
log "Running initial bridge probe..."
PROBE_RESULT="$(python3 - "${TRIGGER_FILE}" "${STATUS_FILE}" "${ORBIX_USER}" "${ORBIX_GROUP}" <<'PY'
import grp, json, os, pwd, sys, tempfile, time, uuid

trigger_file, status_file, orbix_user, orbix_group = sys.argv[1:5]
req_id = str(uuid.uuid4())
payload = {
    "version": 1,
    "request_id": req_id,
    "action": "probe",
}

uid = pwd.getpwnam(orbix_user).pw_uid
gid = grp.getgrnam(orbix_group).gr_gid
parent = os.path.dirname(os.path.abspath(trigger_file))
fd, tmp = tempfile.mkstemp(prefix=".reload-request.", suffix=".tmp", dir=parent)
try:
    with os.fdopen(fd, "w", encoding="utf-8", newline="\n") as fh:
        json.dump(payload, fh)
        fh.write("\n")
        fh.flush()
        os.fsync(fh.fileno())
    os.chmod(tmp, 0o640)
    os.chown(tmp, uid, gid)
    os.replace(tmp, trigger_file)
except Exception:
    try:
        os.unlink(tmp)
    except OSError:
        pass
    raise

deadline = time.monotonic() + 10.0
last_seen = None
while time.monotonic() < deadline:
    if os.path.exists(status_file):
        try:
            with open(status_file, "r", encoding="utf-8") as fh:
                st = json.load(fh)
            if isinstance(st, dict) and st.get("request_id") == req_id:
                last_seen = st
                break
        except (OSError, json.JSONDecodeError):
            pass
    time.sleep(0.2)

if last_seen is None:
    sys.stderr.write("Timed out waiting 10s for orbix-nginx-reload helper to answer probe.\n")
    sys.exit(1)

if not last_seen.get("ok"):
    sys.stderr.write(
        f"Probe failed (status={last_seen.get('status')}): {last_seen.get('error', '')}\n"
    )
    sys.exit(1)

print(json.dumps(last_seen))
PY
)" || {
  warn "Check helper logs with: journalctl -u orbix-nginx-reload.service -n 25 --no-pager"
  die "Initial bridge probe failed."
}

NGINX_VER="$(python3 -c 'import json, sys; print(json.loads(sys.argv[1]).get("nginx_version", "unknown"))' "${PROBE_RESULT}")"
CERTBOT_FOUND="$(python3 -c 'import json, sys; print("yes" if json.loads(sys.argv[1]).get("certbot_found") else "no")' "${PROBE_RESULT}")"

echo ""
echo "Orbix Nginx bridge installed and verified!"
echo "  Nginx version:     ${NGINX_VER}"
echo "  Certbot detected:  ${CERTBOT_FOUND}"
echo "  Include file:      ${INCLUDE_FILE}"
echo "  Published dir:     ${PUBLISHED_DIR} (root:root 0755)"
echo "  Sites staging dir: ${SITES_DIR} (${ORBIX_USER}:${ORBIX_GROUP} 0750)"
echo "  ACME webroot:      ${ACME_DIR}"
echo "  Baseline backup:   ${BASELINE_FILE}"
echo "  Bridge config:     ${BRIDGE_CONFIG_FILE}"
echo "  Systemd watcher:   orbix-nginx-reload.path (active)"
echo "  orbixd.service:    unchanged (NoNewPrivileges=true intact)"
echo ""
echo "Siguiente paso: Activa Nginx desde el panel web: Settings › Proxy"
echo "  (o desde CLI: orbix proxy nginx configure --enable)"
