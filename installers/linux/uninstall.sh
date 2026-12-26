#!/usr/bin/env bash
set -euo pipefail

# Orbix Deploy Linux Uninstaller
# Preserves /var/lib/orbix (SQLite DB, secrets, releases, logs, nginx sites) unless
# --purge is explicitly confirmed. Never deletes SSL certificates.

ORBIX_DATA_DIR="/var/lib/orbix"
BIN_DIR="/usr/local/bin"
SYSTEMD_UNIT="/etc/systemd/system/orbixd.service"
BRIDGE_CONFIG_DIR="/etc/orbix"
BRIDGE_CONFIG_FILE="/etc/orbix/nginx-bridge.json"
BRIDGE_PUBLISHED_DIR="/etc/nginx/orbix-sites"
BRIDGE_HELPER="/usr/local/libexec/orbix-nginx-reload"
BRIDGE_PATH_UNIT="/etc/systemd/system/orbix-nginx-reload.path"
BRIDGE_SERVICE_UNIT="/etc/systemd/system/orbix-nginx-reload.service"
PURGE=false
YES=false

for arg in "$@"; do
  case "${arg}" in
    --purge) PURGE=true ;;
    --yes) YES=true ;;
    *) echo "Unknown flag: ${arg}" >&2; exit 1 ;;
  esac
done

if [[ "${EUID}" -ne 0 ]]; then
  echo "Error: run this uninstaller with sudo or as root." >&2
  exit 1
fi

echo "==> Stopping and disabling orbixd service..."
systemctl disable --now orbixd 2>/dev/null || true
rm -f "${SYSTEMD_UNIT}"

echo "==> Removing Orbix Nginx bridge (if installed)..."
systemctl disable --now orbix-nginx-reload.path 2>/dev/null || true
systemctl stop orbix-nginx-reload.service 2>/dev/null || true
rm -f "${BRIDGE_PATH_UNIT}" "${BRIDGE_SERVICE_UNIT}"

BRIDGE_INCLUDES=()
BRIDGE_PUBLISHED_DIRS=()
if [[ -f "${BRIDGE_CONFIG_FILE}" ]] && command -v python3 >/dev/null 2>&1; then
  CFG_INCLUDE=""
  CFG_INCLUDE="$(python3 - "${BRIDGE_CONFIG_FILE}" <<'PY' 2>/dev/null || true
import json, os, sys
with open(sys.argv[1], "r", encoding="utf-8") as fh:
    data = json.load(fh)
val = data.get("include_file", "")
if isinstance(val, str) and val.startswith("/etc/nginx/") and os.path.basename(val).startswith("zz-orbix-managed"):
    print(val)
PY
)"
  if [[ -n "${CFG_INCLUDE}" ]]; then
    BRIDGE_INCLUDES+=("${CFG_INCLUDE}")
  fi

  CFG_PUBLISHED=""
  CFG_PUBLISHED="$(python3 - "${BRIDGE_CONFIG_FILE}" <<'PY' 2>/dev/null || true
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
  if [[ -n "${CFG_PUBLISHED}" ]]; then
    BRIDGE_PUBLISHED_DIRS+=("${CFG_PUBLISHED}")
  fi
fi

BRIDGE_INCLUDES+=(
  "/etc/nginx/sites-enabled/zz-orbix-managed"
  "/etc/nginx/conf.d/zz-orbix-managed.conf"
)
BRIDGE_PUBLISHED_DIRS+=("${BRIDGE_PUBLISHED_DIR}")

REMOVED_NGINX_ARTIFACTS=false
for inc in "${BRIDGE_INCLUDES[@]}"; do
  if [[ -f "${inc}" ]]; then
    echo "    Removing Nginx include ${inc}..."
    rm -f "${inc}"
    REMOVED_NGINX_ARTIFACTS=true
  fi
done

for pub_dir in "${BRIDGE_PUBLISHED_DIRS[@]}"; do
  if [[ -d "${pub_dir}" && ! -L "${pub_dir}" ]]; then
    echo "    Removing published Nginx sites directory ${pub_dir}..."
    rm -rf "${pub_dir}"
    REMOVED_NGINX_ARTIFACTS=true
  fi
done

rm -f "${BRIDGE_HELPER}" "${BRIDGE_CONFIG_FILE}"
rmdir "${BRIDGE_CONFIG_DIR}" 2>/dev/null || true

if [[ "${REMOVED_NGINX_ARTIFACTS}" == "true" ]] && command -v nginx >/dev/null 2>&1; then
  if nginx -t; then
    if systemctl is-active --quiet nginx 2>/dev/null; then
      systemctl reload nginx
      echo "    Nginx validated and reloaded."
    fi
  else
    echo "Warning: 'nginx -t' failed after removing Orbix bridge artifacts; Nginx was NOT reloaded." >&2
  fi
fi

systemctl daemon-reload

echo "==> Removing orbixd and orbix binaries..."
rm -f "${BIN_DIR}/orbixd" "${BIN_DIR}/orbix"

if [[ "${PURGE}" == "true" ]]; then
  if [[ "${YES}" != "true" ]]; then
    read -r -p "PERMANENTLY DELETE all persistent data in ${ORBIX_DATA_DIR}? Type 'DELETE' to confirm: " ans
    if [[ "${ans}" != "DELETE" ]]; then
      echo "Aborted data deletion; ${ORBIX_DATA_DIR} was preserved."
      exit 0
    fi
  fi
  echo "==> Purging ${ORBIX_DATA_DIR}..."
  rm -rf "${ORBIX_DATA_DIR}"
else
  echo "==> Persistent data (including nginx sites/) preserved at ${ORBIX_DATA_DIR} (pass --purge to remove)."
fi

echo "Orbix Deploy uninstalled."
