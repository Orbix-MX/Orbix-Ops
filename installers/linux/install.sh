#!/usr/bin/env bash
set -euo pipefail

# Orbix Deploy Linux Installer (Ubuntu / Debian — AMD64 & ARM64)
# Supports both fresh installation and safe in-place upgrades without touching user data.

ORBIX_USER="orbix"
ORBIX_DATA_DIR="/var/lib/orbix"
BIN_DIR="/usr/local/bin"
SYSTEMD_UNIT="/etc/systemd/system/orbixd.service"
SOURCE_DIR="${1:-./bin}"

if [[ "${EUID}" -ne 0 ]]; then
  echo "Error: run this installer with sudo or as root." >&2
  exit 1
fi

echo "==> Checking prerequisites..."
if ! command -v git >/dev/null 2>&1; then
  echo "Error: git is required. Install it with: sudo apt-get update && sudo apt-get install -y git" >&2
  exit 1
fi

ARCH="$(uname -m)"
case "${ARCH}" in
  x86_64|amd64) GOARCH="amd64" ;;
  aarch64|arm64) GOARCH="arm64" ;;
  *) echo "Error: unsupported architecture ${ARCH}" >&2; exit 1 ;;
esac

ORBIXD_SRC="${SOURCE_DIR}/orbixd"
ORBIX_SRC="${SOURCE_DIR}/orbix"
[[ -f "${SOURCE_DIR}/orbixd-linux-${GOARCH}" ]] && ORBIXD_SRC="${SOURCE_DIR}/orbixd-linux-${GOARCH}"
[[ -f "${SOURCE_DIR}/orbix-linux-${GOARCH}" ]] && ORBIX_SRC="${SOURCE_DIR}/orbix-linux-${GOARCH}"

if [[ ! -f "${ORBIXD_SRC}" || ! -f "${ORBIX_SRC}" ]]; then
  echo "Error: expected orbixd and orbix binaries inside '${SOURCE_DIR}'." >&2
  echo "Build them first with: go build -o bin/orbixd ./cmd/orbixd && go build -o bin/orbix ./cmd/orbix" >&2
  exit 1
fi

echo "==> Ensuring system user '${ORBIX_USER}' and data directory '${ORBIX_DATA_DIR}'..."
if ! id -u "${ORBIX_USER}" >/dev/null 2>&1; then
  useradd --system --home-dir "${ORBIX_DATA_DIR}" --shell /usr/sbin/nologin --create-home "${ORBIX_USER}"
fi
mkdir -p "${ORBIX_DATA_DIR}" "${ORBIX_DATA_DIR}/releases" "${ORBIX_DATA_DIR}/logs" "${ORBIX_DATA_DIR}/bin" "${ORBIX_DATA_DIR}/backups"
chown -R "${ORBIX_USER}:${ORBIX_USER}" "${ORBIX_DATA_DIR}"
chmod 0750 "${ORBIX_DATA_DIR}"

if systemctl is-active --quiet orbixd 2>/dev/null; then
  echo "==> Stopping existing orbixd service for upgrade..."
  systemctl stop orbixd
fi

echo "==> Installing binaries to ${BIN_DIR}..."
install -m 0755 "${ORBIXD_SRC}" "${BIN_DIR}/orbixd"
install -m 0755 "${ORBIX_SRC}" "${BIN_DIR}/orbix"

if [[ ! -f "${ORBIX_DATA_DIR}/admin.token" ]]; then
  echo "==> Initializing configuration and Admin API token..."
  sudo -u "${ORBIX_USER}" "${BIN_DIR}/orbix" init --data-dir "${ORBIX_DATA_DIR}"
  chmod 0600 "${ORBIX_DATA_DIR}/admin.token"
fi

echo "==> Installing and enabling systemd unit..."
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
install -m 0644 "${SCRIPT_DIR}/orbixd.service" "${SYSTEMD_UNIT}"
systemctl daemon-reload
systemctl enable --now orbixd

echo ""
echo "Orbix Deploy installed and running!"
echo "  Service status: systemctl status orbixd"
echo "  Verify CLI:     sudo -u ${ORBIX_USER} ORBIX_DATA_DIR=${ORBIX_DATA_DIR} orbix status"
echo "  (Add your operator user to group '${ORBIX_USER}' if you want direct CLI access.)"
