#!/usr/bin/env bash
# Decide whether a push to main should cut a desktop release.
#
# Usage: scripts/release-decide.sh <before-sha> <head-sha> [remote]
#   before-sha  previous main head (github.event.before); an all-zero or
#               unknown SHA is treated as "no previous version".
#   head-sha    new main head (github.sha).
#   remote      git remote checked for an existing tag (default: origin).
# The repo is $RELEASE_DECIDE_REPO or the current directory.
#
# Prints KEY=VALUE lines (also suitable for $GITHUB_OUTPUT):
#   release=true|false  version=<mygo.json version at head>
#   tag=desktop-v<version>
#   reason=version-changed|version-unchanged|tag-exists
# Exits non-zero if mygo.json at head is missing/invalid, so a broken
# version fails loudly instead of silently skipping a release.
set -euo pipefail

BEFORE="${1:-}"
HEAD_SHA="${2:-}"
REMOTE="${3:-origin}"
REPO="${RELEASE_DECIDE_REPO:-.}"

if [[ -z "$HEAD_SHA" ]]; then
  echo "usage: $0 <before-sha> <head-sha> [remote]" >&2
  exit 2
fi

# Print the mygo.json version at a ref; print nothing on any failure.
version_at() {
  git -C "$REPO" show "$1:mygo.json" 2>/dev/null |
    python3 -c 'import json,sys; print(json.load(sys.stdin).get("version",""))' 2>/dev/null || true
}

HEAD_VERSION="$(version_at "$HEAD_SHA")"
case "$HEAD_VERSION" in
  ''|*[!0-9A-Za-z.-]*)
    echo "error: no valid mygo.json version at $HEAD_SHA" >&2
    exit 1
    ;;
esac

TAG="desktop-v${HEAD_VERSION}"

if [[ "$BEFORE" =~ ^0+$ ]]; then
  PREVIOUS_VERSION=""
else
  PREVIOUS_VERSION="$(version_at "$BEFORE")"
fi

release=false
if [[ "$HEAD_VERSION" == "$PREVIOUS_VERSION" ]]; then
  reason="version-unchanged"
elif git -C "$REPO" ls-remote --exit-code --tags "$REMOTE" "refs/tags/${TAG}" >/dev/null 2>&1; then
  reason="tag-exists"
else
  release=true
  reason="version-changed"
fi

printf 'release=%s\nversion=%s\ntag=%s\nreason=%s\n' "$release" "$HEAD_VERSION" "$TAG" "$reason"
