#!/usr/bin/env bash
# Build desktop release packages for Windows, Linux and macOS on this computer.
#   ./scripts/build-release.sh                 # all platforms, version from mygo.json
#   ./scripts/build-release.sh macos           # macOS only (.app and .dmg)
#   ./scripts/build-release.sh windows         # Windows installers
#   ./scripts/build-release.sh linux           # Linux packages and archives
#   ./scripts/build-release.sh all 1.2.3       # all platforms, set version
# Set SKIP_TESTS=1 to skip the test suite before building.
set -euo pipefail
cd "$(dirname "$0")/.."

TARGET="${1:-all}"
CONFIG_VERSION="$(python3 -c 'import json; print(json.load(open("mygo.json"))["version"])')"
VERSION="${2:-$CONFIG_VERSION}"

case "$TARGET" in
  all) PLATFORMS="darwin/universal,windows/amd64,windows/arm64,linux/amd64,linux/arm64" ;;
  macos|darwin|mac) PLATFORMS="darwin/universal" ;;
  windows|win) PLATFORMS="windows/amd64,windows/arm64" ;;
  linux) PLATFORMS="linux/amd64,linux/arm64" ;;
  *)
    echo "usage: $0 [all|macos|windows|linux] [version]" >&2
    exit 2
    ;;
esac

if [[ "${SKIP_TESTS:-0}" != "1" ]]; then
  ./scripts/test.sh
fi

if [[ -z "${MYGO_UPDATER_PRIVATE_KEY:-}" && -f .mygo-keys/mygo-update.key ]]; then
  export MYGO_UPDATER_PRIVATE_KEY="$(cat .mygo-keys/mygo-update.key)"
  echo "note: using local update key from .mygo-keys/mygo-update.key (never commit it)." >&2
elif [[ -z "${MYGO_UPDATER_PRIVATE_KEY:-}" ]]; then
  echo "note: MYGO_UPDATER_PRIVATE_KEY is not set; update files are not signed." >&2
fi

OUT="${OUT:-dist/release}"
echo "==> building $PLATFORMS (version $VERSION) into $OUT"
go tool mygo build -version "$VERSION" -platform "$PLATFORMS" -o "$OUT"

echo "==> done. Packages are in $OUT:"
find "$OUT" -maxdepth 2 -type f \( -name "*.dmg" -o -name "*.exe" -o -name "*.deb" -o -name "*.rpm" -o -name "*.tar.gz" -o -name "PKGBUILD" \) -print 2>/dev/null | sort
