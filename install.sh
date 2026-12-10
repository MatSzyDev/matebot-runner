#!/usr/bin/env sh
# MateBot Runner installer for macOS and Linux.
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/MatSzyDev/matebot-runner/main/install.sh | sh
#   curl -fsSL .../install.sh | sh -s -- --url https://bot.matebot.eu --token mbnode_...
set -eu

REPO="MatSzyDev/matebot-runner"
BASE_URL="https://github.com/${REPO}/releases/latest/download"
DEFAULT_BIN_DIR="${HOME}/.local/bin"
BIN_DIR="$DEFAULT_BIN_DIR"
# Prefer a directory that is already in PATH so the one-liner can start the runner.
case ":${PATH}:" in
    *":${DEFAULT_BIN_DIR}:"*) ;;
    *) if [ -d /usr/local/bin ] && [ -w /usr/local/bin ]; then BIN_DIR="/usr/local/bin"; fi ;;
esac
URL=""
TOKEN=""
NAME=""

usage() {
    cat <<'EOF'
MateBot Runner installer

Options:
  --url URL       MateBot hub URL (optional, runs init)
  --token TOKEN   node token mbnode_... (optional, runs init)
  --name NAME     node name (optional)
  -h, --help      show this help
EOF
}

while [ $# -gt 0 ]; do
    case "$1" in
        --url) URL="${2:-}"; shift 2 ;;
        --token) TOKEN="${2:-}"; shift 2 ;;
        --name) NAME="${2:-}"; shift 2 ;;
        -h|--help) usage; exit 0 ;;
        *) echo "Unknown argument: $1" >&2; usage >&2; exit 2 ;;
    esac
done

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$OS" in
    darwin) OS="darwin" ;;
    linux) OS="linux" ;;
    *) echo "Unsupported OS: $OS (macOS and Linux only; Windows: use install.ps1)" >&2; exit 1 ;;
esac

ARCH="$(uname -m)"
case "$ARCH" in
    x86_64|amd64) ARCH="amd64" ;;
    arm64|aarch64) ARCH="arm64" ;;
    *) echo "Unsupported architecture: $ARCH" >&2; exit 1 ;;
esac

ARCHIVE="matebot-runner_${OS}_${ARCH}.tar.gz"
TMP_DIR="$(mktemp -d 2>/dev/null || mktemp -d -t matebot-runner)"
cleanup() { rm -rf "$TMP_DIR"; }
trap cleanup EXIT INT TERM

echo "Downloading ${ARCHIVE}…"
curl -fsSL --retry 3 -o "${TMP_DIR}/${ARCHIVE}" "${BASE_URL}/${ARCHIVE}"
curl -fsSL --retry 3 -o "${TMP_DIR}/checksums.txt" "${BASE_URL}/checksums.txt"

EXPECTED="$(grep " ${ARCHIVE}\$" "${TMP_DIR}/checksums.txt" | awk '{print $1}')"
if [ -z "$EXPECTED" ]; then
    echo "Checksum for ${ARCHIVE} not found." >&2
    exit 1
fi
if command -v sha256sum >/dev/null 2>&1; then
    ACTUAL="$(sha256sum "${TMP_DIR}/${ARCHIVE}" | awk '{print $1}')"
elif command -v shasum >/dev/null 2>&1; then
    ACTUAL="$(shasum -a 256 "${TMP_DIR}/${ARCHIVE}" | awk '{print $1}')"
else
    echo "No SHA-256 tool found (sha256sum or shasum)." >&2
    exit 1
fi
if [ "$EXPECTED" != "$ACTUAL" ]; then
    echo "Checksum mismatch!" >&2
    exit 1
fi

mkdir -p "$BIN_DIR"
tar -xzf "${TMP_DIR}/${ARCHIVE}" -C "$TMP_DIR"
install -m 0755 "${TMP_DIR}/matebot-runner" "${BIN_DIR}/matebot-runner"

echo "Installed: ${BIN_DIR}/matebot-runner"
case ":${PATH}:" in
    *":${BIN_DIR}:"*) ;;
    *) echo "Add this to your shell profile: export PATH=\"${BIN_DIR}:\$PATH\"" ;;
esac

if [ -n "$URL" ] && [ -n "$TOKEN" ]; then
    if [ -n "$NAME" ]; then
        "${BIN_DIR}/matebot-runner" init --url "$URL" --token "$TOKEN" --name "$NAME"
    else
        "${BIN_DIR}/matebot-runner" init --url "$URL" --token "$TOKEN"
    fi
    echo "Next: matebot-runner start"
else
    echo "Next: matebot-runner init --url https://bot.matebot.eu --token mbnode_..."
fi
echo "Background service: matebot-runner service install"
