#!/usr/bin/env bash
# Build the native desktop app. Extra flags go to `mygo build`.
#   ./scripts/build.sh                         # all release targets
#   ./scripts/build.sh -platform linux/amd64   # one target
#   ./scripts/build.sh -skip-dmg               # local build without a DMG
set -euo pipefail
cd "$(dirname "$0")/.."

PLATFORMS="darwin/universal,windows/amd64,windows/arm64,linux/amd64,linux/arm64"
if [[ "${1:-}" == "-platform" ]]; then
  PLATFORMS="$2"
  shift 2
fi
if [[ "${1:-}" == "-platform="* ]]; then
  PLATFORMS="${1#-platform=}"
  shift
fi

# Update signing key: $MYGO_UPDATER_PRIVATE_KEY if exported, else
# $MYGO_UPDATER_KEY_FILE (default /etc/secrets/intunja.key, a directory
# holding mygo-update.key, or the key file itself), else the legacy
# .mygo-keys/mygo-update.key. Never commit the key.
if [[ -z "${MYGO_UPDATER_PRIVATE_KEY:-}" ]]; then
  UPDATER_KEY_FILE="${MYGO_UPDATER_KEY_FILE:-/etc/secrets/intunja.key}"
  if [[ -d "$UPDATER_KEY_FILE" ]]; then
    UPDATER_KEY_FILE="$UPDATER_KEY_FILE/mygo-update.key"
  fi
  if [[ -f "$UPDATER_KEY_FILE" ]]; then
    MYGO_UPDATER_PRIVATE_KEY="$(cat "$UPDATER_KEY_FILE")"
    export MYGO_UPDATER_PRIVATE_KEY
    echo "note: using local update key from $UPDATER_KEY_FILE (never commit it)." >&2
  elif [[ -f .mygo-keys/mygo-update.key ]]; then
    MYGO_UPDATER_PRIVATE_KEY="$(cat .mygo-keys/mygo-update.key)"
    export MYGO_UPDATER_PRIVATE_KEY
    echo "note: using local update key from .mygo-keys/mygo-update.key (never commit it)." >&2
  else
    echo "note: MYGO_UPDATER_PRIVATE_KEY is not set; apps build, update files are not signed." >&2
  fi
fi

exec go tool mygo build -platform "${PLATFORMS}" "$@"
