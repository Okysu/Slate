#!/bin/sh
# POSIX sh installer for git-slate CLI (installs to ~/.local/bin, never touches Git exec-path).
set -eu

VERSION="${GIT_SLATE_VERSION:-latest}"
BASE_URL="${GIT_SLATE_BASE_URL:-https://github.com/git-slate/git-slate/releases/download}"
INSTALL_DIR="${GIT_SLATE_INSTALL_DIR:-$HOME/.local/bin}"

OS=$(uname -s | tr '[:upper:]' '[:lower:]')
ARCH=$(uname -m)
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) echo "Unsupported architecture: $ARCH" >&2; exit 1 ;;
esac

if [ "$VERSION" = "latest" ]; then
  echo "Please set GIT_SLATE_VERSION (e.g. v0.1.0)" >&2
  exit 1
fi

VER_NO_V=$(printf '%s' "$VERSION" | sed 's/^v//')
ARCHIVE="git-slate-cli_${VER_NO_V}_${OS}_${ARCH}.tar.gz"
TMPDIR=$(mktemp -d)
trap 'rm -rf "$TMPDIR"' EXIT

echo "Downloading ${BASE_URL}/${VERSION}/${ARCHIVE}..."
curl -fsSL "${BASE_URL}/${VERSION}/${ARCHIVE}" -o "$TMPDIR/$ARCHIVE"
curl -fsSL "${BASE_URL}/${VERSION}/checksums.txt" -o "$TMPDIR/checksums.txt"

EXPECTED=$(grep " ${ARCHIVE}\$" "$TMPDIR/checksums.txt" | awk '{print $1}')
if [ -n "$EXPECTED" ]; then
  if command -v sha256sum >/dev/null 2>&1; then
    ACTUAL=$(sha256sum "$TMPDIR/$ARCHIVE" | awk '{print $1}')
  else
    ACTUAL=$(shasum -a 256 "$TMPDIR/$ARCHIVE" | awk '{print $1}')
  fi
  if [ "$EXPECTED" != "$ACTUAL" ]; then
    echo "SHA256 mismatch! expected=$EXPECTED actual=$ACTUAL" >&2
    exit 1
  fi
fi

mkdir -p "$INSTALL_DIR"
tar -xzf "$TMPDIR/$ARCHIVE" -C "$TMPDIR"
install -m 0755 "$TMPDIR/git-slate" "$INSTALL_DIR/git-slate"

echo "Installed git-slate to $INSTALL_DIR/git-slate"
case ":$PATH:" in
  *":$INSTALL_DIR:"*) ;;
  *) echo "Add $INSTALL_DIR to your PATH to use 'git slate'." ;;
esac
