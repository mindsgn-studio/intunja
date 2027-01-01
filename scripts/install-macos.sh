#!/usr/bin/env bash
# Install and run the built macOS release (Intunja.app) on this Mac.
#   ./scripts/build-release.sh macos
#   ./scripts/install-macos.sh                 # find the newest build under dist/release
#   ./scripts/install-macos.sh path/to/Intunja.dmg
#   ./scripts/install-macos.sh path/to/Intunja.app
set -euo pipefail
cd "$(dirname "$0")/.."

if [[ "$(uname -s)" != "Darwin" ]]; then
  echo "error: this script only runs on macOS." >&2
  exit 1
fi
if ! command -v hdiutil >/dev/null 2>&1; then
  echo "error: hdiutil is missing." >&2
  exit 1
fi

INPUT="${1:-}"
MOUNT_DIR=""
APP_SRC=""
APP_NAME="Intunja.app"
cleanup() {
  if [[ -n "$MOUNT_DIR" && -d "$MOUNT_DIR" ]]; then
    hdiutil detach "$MOUNT_DIR" -quiet || true
    rmdir "$MOUNT_DIR" 2>/dev/null || true
  fi
}
trap cleanup EXIT

find_release() {
  local dir="$1"
  [[ -d "$dir" ]] || return 0
  # Prefer an .app, then a .dmg.
  find "$dir" -type d -name "$APP_NAME" -print -quit
  find "$dir" -type f -name "*.dmg" -print -quit
}

if [[ -z "$INPUT" ]]; then
  INPUT="$(find_release dist/release | head -n 1)"
  if [[ -z "$INPUT" ]]; then
    INPUT="$(find_release build | head -n 1)"
  fi
fi
if [[ -z "$INPUT" || ! -e "$INPUT" ]]; then
  echo "error: no built macOS release found. Run ./scripts/build-release.sh macos first." >&2
  exit 1
fi

case "$INPUT" in
  *.app)
    APP_SRC="$INPUT"
    ;;
  *.dmg)
    MOUNT_DIR="$(mktemp -d "${TMPDIR:-/tmp}/intunja-dmg.XXXXXX")"
    echo "==> mounting $INPUT"
    hdiutil attach "$INPUT" -nobrowse -readonly -mountpoint "$MOUNT_DIR" -quiet
    APP_SRC="$(find "$MOUNT_DIR" -maxdepth 2 -type d -name "$APP_NAME" -print -quit)"
    if [[ -z "$APP_SRC" ]]; then
      echo "error: $APP_NAME not found in $INPUT" >&2
      exit 1
    fi
    ;;
  *)
    echo "error: expected an .app or .dmg path, got $INPUT" >&2
    exit 2
    ;;
esac

DEST_DIR="/Applications"
if [[ ! -w "$DEST_DIR" ]]; then
  DEST_DIR="$HOME/Applications"
  mkdir -p "$DEST_DIR"
fi
DEST="$DEST_DIR/$APP_NAME"

echo "==> installing $APP_SRC to $DEST"
rm -rf "$DEST"
ditto "$APP_SRC" "$DEST"
# Local builds may carry a download quarantine flag; clear it for this build.
xattr -dr com.apple.quarantine "$DEST" 2>/dev/null || true

echo "==> starting $APP_NAME"
open "$DEST"
