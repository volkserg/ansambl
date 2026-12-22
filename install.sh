#!/usr/bin/env sh
set -eu

REPO="${ANSAMBL_REPO:-volkserg/ansambl}"
BIN_DIR="${BIN_DIR:-/usr/local/bin}"
VERSION="${ANSAMBL_VERSION:-}"

need_cmd() {
  if ! command -v "$1" >/dev/null 2>&1; then
    echo "Error: required command '$1' not found" >&2
    exit 1
  fi
}

need_cmd curl
need_cmd tar

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$OS" in
  linux|darwin) ;;
  *)
    echo "Error: unsupported OS '$OS' (supported: linux, darwin)" >&2
    exit 1
    ;;
esac

ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *)
    echo "Error: unsupported architecture '$ARCH' (supported: amd64, arm64)" >&2
    exit 1
    ;;
esac

if [ -z "$VERSION" ]; then
  EFFECTIVE_URL="$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/${REPO}/releases/latest")"
  VERSION="${EFFECTIVE_URL##*/}"
fi

VERSION="${VERSION#v}"
if [ -z "$VERSION" ] || [ "$VERSION" = "latest" ]; then
  echo "Error: failed to resolve latest release version for ${REPO}" >&2
  exit 1
fi

ARCHIVE="ansambl_${VERSION}_${OS}_${ARCH}.tar.gz"
BASE_URL="https://github.com/${REPO}/releases/download/v${VERSION}"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "Downloading ansambl v${VERSION} (${OS}/${ARCH})..."
curl -fsSL "${BASE_URL}/${ARCHIVE}" -o "${TMP_DIR}/${ARCHIVE}"
curl -fsSL "${BASE_URL}/sha256sums.txt" -o "${TMP_DIR}/sha256sums.txt"

EXPECTED_SHA="$(awk -v file="$ARCHIVE" '$2 == file { print $1 }' "${TMP_DIR}/sha256sums.txt")"
if [ -z "$EXPECTED_SHA" ]; then
  echo "Error: checksum for ${ARCHIVE} not found in sha256sums.txt" >&2
  exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL_SHA="$(sha256sum "${TMP_DIR}/${ARCHIVE}" | awk '{ print $1 }')"
elif command -v shasum >/dev/null 2>&1; then
  ACTUAL_SHA="$(shasum -a 256 "${TMP_DIR}/${ARCHIVE}" | awk '{ print $1 }')"
else
  echo "Warning: sha256sum/shasum not found; skipping checksum verification" >&2
  ACTUAL_SHA="$EXPECTED_SHA"
fi

if [ "$ACTUAL_SHA" != "$EXPECTED_SHA" ]; then
  echo "Error: checksum mismatch for ${ARCHIVE}" >&2
  echo "  expected: ${EXPECTED_SHA}" >&2
  echo "  actual:   ${ACTUAL_SHA}" >&2
  exit 1
fi

tar -xzf "${TMP_DIR}/${ARCHIVE}" -C "$TMP_DIR" ansambl

if [ -d "$BIN_DIR" ] && [ -w "$BIN_DIR" ]; then
  install -m 0755 "${TMP_DIR}/ansambl" "${BIN_DIR}/ansambl"
elif [ ! -e "$BIN_DIR" ] && mkdir -p "$BIN_DIR" 2>/dev/null; then
  install -m 0755 "${TMP_DIR}/ansambl" "${BIN_DIR}/ansambl"
else
  echo "Installing to ${BIN_DIR} (requires sudo)..."
  sudo mkdir -p "$BIN_DIR"
  sudo install -m 0755 "${TMP_DIR}/ansambl" "${BIN_DIR}/ansambl"
fi

echo "Installed: $("${BIN_DIR}/ansambl" --version) -> ${BIN_DIR}/ansambl"
case ":${PATH}:" in
  *":${BIN_DIR}:"*) ;;
  *)
    echo "Note: add ${BIN_DIR} to your PATH to run 'ansambl' from anywhere." >&2
    ;;
esac
