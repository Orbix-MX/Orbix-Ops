#!/bin/sh
# Orbix Deploy Linux Remote Installer & Updater
# Usage:
#   curl -sSL https://deploy.orbixmx.com/install.sh | sudo sh
#   curl -sSL https://deploy.orbixmx.com/install.sh | sudo sh -s -- --prerelease
#   curl -sSL https://deploy.orbixmx.com/install.sh | sudo sh -s -- --version v0.4.0-beta.4
#
# Environment variables:
#   ORBIX_VERSION   Specific version or tag (e.g. v0.3.0 or 0.4.0-beta.4)
#   ORBIX_CHANNEL   Release channel: stable (default) or prerelease
#   ORBIX_FORCE     Set to 1 to reinstall even if already at target version
#   ORBIX_REPO      GitHub repo in owner/name format (default: Orbix-MX/Orbix-Ops)

set -eu

REPO="${ORBIX_REPO:-Orbix-MX/Orbix-Ops}"
CHANNEL="${ORBIX_CHANNEL:-stable}"
VERSION="${ORBIX_VERSION:-}"
FORCE="${ORBIX_FORCE:-0}"
DRY_RUN=0
TMP_DIR=""

usage() {
  cat <<'EOF'
Orbix Deploy Linux Installer & Updater

Usage:
  curl -sSL https://deploy.orbixmx.com/install.sh | sudo sh
  curl -sSL https://deploy.orbixmx.com/install.sh | sudo sh -s -- [options]

Options:
  --version <ver>   Install a specific version (e.g. v0.3.0 or 0.4.0-beta.4)
  --prerelease      Install the latest release including prereleases (beta/rc)
  --channel <ch>    Release channel: stable (default) or prerelease
  --force           Reinstall even if the target version is already installed
  --dry-run         Resolve version and URLs without downloading or modifying host
  -h, --help        Show this help message
EOF
}

log() {
  printf '==> %s\n' "$*"
}

warn() {
  printf 'Warning: %s\n' "$*" >&2
}

die() {
  printf 'Error: %s\n' "$*" >&2
  exit 1
}

cleanup() {
  if [ -n "${TMP_DIR}" ] && [ -d "${TMP_DIR}" ]; then
    rm -rf "${TMP_DIR}"
  fi
}

trap cleanup EXIT INT TERM

while [ "$#" -gt 0 ]; do
  case "$1" in
    --version)
      [ "$#" -ge 2 ] || die "--version requires a value"
      VERSION="$2"
      shift 2
      ;;
    --version=*)
      VERSION="${1#*=}"
      shift
      ;;
    --prerelease)
      CHANNEL="prerelease"
      shift
      ;;
    --channel)
      [ "$#" -ge 2 ] || die "--channel requires a value"
      CHANNEL="$2"
      shift 2
      ;;
    --channel=*)
      CHANNEL="${1#*=}"
      shift
      ;;
    --force)
      FORCE=1
      shift
      ;;
    --dry-run)
      DRY_RUN=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      die "Unknown option: $1 (use --help for usage)"
      ;;
  esac
done

case "${CHANNEL}" in
  stable|prerelease) ;;
  *) die "Invalid channel '${CHANNEL}'. Expected 'stable' or 'prerelease'." ;;
esac

OS="$(uname -s)"
case "${OS}" in
  Linux) ;;
  MINGW*|MSYS*|CYGWIN*)
    die "Windows detected. Use PowerShell instead: irm https://deploy.orbixmx.com/install.ps1 | iex (or: winget install OrbixMX.OrbixDeploy)"
    ;;
  Darwin)
    die "macOS is not supported as an Orbix Deploy daemon host (supported: Ubuntu/Debian Linux and Windows)."
    ;;
  *)
    die "Unsupported operating system: ${OS}"
    ;;
esac

RAW_ARCH="$(uname -m)"
case "${RAW_ARCH}" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) die "Unsupported CPU architecture: ${RAW_ARCH} (supported: amd64, arm64)" ;;
esac

if command -v curl >/dev/null 2>&1; then
  HTTP_CLIENT="curl"
elif command -v wget >/dev/null 2>&1; then
  HTTP_CLIENT="wget"
else
  die "Either 'curl' or 'wget' is required."
fi

http_get() {
  url="$1"
  if [ "${HTTP_CLIENT}" = "curl" ]; then
    curl -fsSL -H "User-Agent: orbix-deploy-installer" "${url}"
  else
    wget -qO- --header="User-Agent: orbix-deploy-installer" "${url}"
  fi
}

http_download() {
  url="$1"
  dest="$2"
  if [ "${HTTP_CLIENT}" = "curl" ]; then
    curl -fsSL --retry 3 --retry-delay 2 -H "User-Agent: orbix-deploy-installer" -o "${dest}" "${url}"
  else
    wget -q --tries=3 --header="User-Agent: orbix-deploy-installer" -O "${dest}" "${url}"
  fi
}

extract_first_tag_from_json() {
  awk '
    match($0, /"tag_name"[[:space:]]*:[[:space:]]*"[^"]+"/) {
      s = substr($0, RSTART, RLENGTH)
      sub(/^"tag_name"[[:space:]]*:[[:space:]]*"/, "", s)
      sub(/"$/, "", s)
      print s
      exit
    }
  '
}

resolve_latest_tag() {
  if [ "${CHANNEL}" = "stable" ]; then
    if [ "${HTTP_CLIENT}" = "curl" ]; then
      effective_url="$(curl -fsSLI -o /dev/null -w '%{url_effective}' -H "User-Agent: orbix-deploy-installer" "https://github.com/${REPO}/releases/latest" 2>/dev/null || true)"
      case "${effective_url}" in
        */releases/tag/*)
          printf '%s\n' "${effective_url##*/releases/tag/}"
          return 0
          ;;
      esac
    fi
    api_body="$(http_get "https://api.github.com/repos/${REPO}/releases/latest" 2>/dev/null || true)"
    tag="$(printf '%s\n' "${api_body}" | extract_first_tag_from_json)"
    if [ -n "${tag}" ]; then
      printf '%s\n' "${tag}"
      return 0
    fi
    die "Could not resolve latest stable release from ${REPO}. Specify a version with --version vX.Y.Z or try --prerelease."
  else
    api_body="$(http_get "https://api.github.com/repos/${REPO}/releases?per_page=10" 2>/dev/null || true)"
    tag="$(printf '%s\n' "${api_body}" | extract_first_tag_from_json)"
    if [ -n "${tag}" ]; then
      printf '%s\n' "${tag}"
      return 0
    fi
    die "Could not resolve latest prerelease from ${REPO} (GitHub API may be rate-limited). Specify --version vX.Y.Z explicitly."
  fi
}

if [ -n "${VERSION}" ]; then
  case "${VERSION}" in
    v*) TAG="${VERSION}" ;;
    *) TAG="v${VERSION}" ;;
  esac
else
  log "Resolving latest ${CHANNEL} release from ${REPO}..."
  TAG="$(resolve_latest_tag)"
fi

VER="${TAG#v}"
case "${VER}" in
  ""|*[!0-9A-Za-z._-]*)
    die "Invalid version string: '${TAG}'"
    ;;
esac

CURRENT_VER=""
if command -v orbix >/dev/null 2>&1; then
  CURRENT_VER="$(orbix version 2>/dev/null | awk '{print $2}' | sed 's/^v//' || true)"
fi

if [ -n "${CURRENT_VER}" ]; then
  if [ "${CURRENT_VER}" = "${VER}" ] && [ "${FORCE}" != "1" ]; then
    log "Orbix Deploy v${VER} is already installed."
    printf 'Use --force (or ORBIX_FORCE=1) to reinstall.\n'
    exit 0
  fi
  ACTION="upgrade (${CURRENT_VER} -> ${VER})"
else
  ACTION="install (${VER})"
fi

ASSET="orbix-deploy-${VER}-linux-${ARCH}.tar.gz"
BASE_URL="https://github.com/${REPO}/releases/download/${TAG}"
ASSET_URL="${BASE_URL}/${ASSET}"
SUMS_URL="${BASE_URL}/SHA256SUMS.txt"

if [ "${DRY_RUN}" = "1" ]; then
  printf 'Plan:\n'
  printf '  Action:       %s\n' "${ACTION}"
  printf '  Platform:     linux/%s\n' "${ARCH}"
  printf '  Release tag:  %s\n' "${TAG}"
  printf '  Package URL:  %s\n' "${ASSET_URL}"
  printf '  Checksums:    %s\n' "${SUMS_URL}"
  exit 0
fi

SUDO=""
if [ "$(id -u)" -ne 0 ]; then
  if command -v sudo >/dev/null 2>&1; then
    if sudo -n true 2>/dev/null || [ -t 0 ]; then
      SUDO="sudo"
    else
      die "Root privileges are required. Re-run with: curl -sSL https://deploy.orbixmx.com/install.sh | sudo sh"
    fi
  else
    die "Root privileges are required (sudo not found). Run this script as root."
  fi
fi

command -v tar >/dev/null 2>&1 || die "'tar' is required."
command -v bash >/dev/null 2>&1 || die "'bash' is required to run the bundled systemd installer."
if ! command -v git >/dev/null 2>&1; then
  die "'git' is required. Install it first: sudo apt-get update && sudo apt-get install -y git"
fi

if command -v sha256sum >/dev/null 2>&1; then
  SHA_TOOL="sha256sum"
elif command -v shasum >/dev/null 2>&1; then
  SHA_TOOL="shasum"
else
  die "Either 'sha256sum' or 'shasum' is required for package verification."
fi

TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/orbix-install.XXXXXX")"

log "Starting Orbix Deploy ${ACTION} on linux/${ARCH}..."
log "Downloading ${ASSET}..."
http_download "${ASSET_URL}" "${TMP_DIR}/${ASSET}"

log "Downloading SHA256SUMS.txt..."
http_download "${SUMS_URL}" "${TMP_DIR}/SHA256SUMS.txt"

EXPECTED_SHA="$(awk -v file="${ASSET}" '{
  name = $2
  sub(/^\*/, "", name)
  if (name == file) {
    print tolower($1)
    exit
  }
}' "${TMP_DIR}/SHA256SUMS.txt")"

[ -n "${EXPECTED_SHA}" ] || die "Checksum for '${ASSET}' not found in SHA256SUMS.txt."

if [ "${SHA_TOOL}" = "sha256sum" ]; then
  ACTUAL_SHA="$(sha256sum "${TMP_DIR}/${ASSET}" | awk '{print tolower($1)}')"
else
  ACTUAL_SHA="$(shasum -a 256 "${TMP_DIR}/${ASSET}" | awk '{print tolower($1)}')"
fi

if [ "${ACTUAL_SHA}" != "${EXPECTED_SHA}" ]; then
  die "SHA-256 verification failed for ${ASSET}! Expected ${EXPECTED_SHA}, got ${ACTUAL_SHA}."
fi
log "SHA-256 verified (${ACTUAL_SHA})."

log "Extracting release archive..."
tar -xzf "${TMP_DIR}/${ASSET}" -C "${TMP_DIR}"

STAGE_DIR="${TMP_DIR}/orbix-deploy-${VER}-linux-${ARCH}"
[ -f "${STAGE_DIR}/install.sh" ] || die "Unexpected archive layout: missing '${STAGE_DIR}/install.sh'."

log "Running bundled installer..."
if [ -n "${SUDO}" ]; then
  "${SUDO}" bash "${STAGE_DIR}/install.sh" "${STAGE_DIR}"
else
  bash "${STAGE_DIR}/install.sh" "${STAGE_DIR}"
fi

echo ""
log "Done! Installed version: $(orbix version 2>/dev/null || printf 'v%s' "${VER}")"
printf 'To upgrade later, re-run the same curl command or use: orbix update apply\n'
