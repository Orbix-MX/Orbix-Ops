#!/usr/bin/env bash
set -euo pipefail

# Orbix Deploy Linux Uninstaller
# Preserves /var/lib/orbix (SQLite DB, secrets, releases, logs) unless --purge is explicitly confirmed.

ORBIX_DATA_DIR="/var/lib/orbix"
BIN_DIR="/usr/local/bin"
SYSTEMD_UNIT="/etc/systemd/system/orbixd.service"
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
  echo "==> Persistent data preserved at ${ORBIX_DATA_DIR} (pass --purge to remove)."
fi

echo "Orbix Deploy uninstalled."
