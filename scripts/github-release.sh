#!/usr/bin/env bash
# Create the desktop Git tag and GitHub release for the version in mygo.json.
# The release is published (public) immediately; release.yml builds and
# attaches the platform assets to it.
#
# Usage:
#   ./scripts/github-release.sh [--draft] [--notes-file FILE] [--dry-run]
#
# Options:
#   --draft            Create a draft release instead of a published one.
#   --publish          Accepted for compatibility; published is the default.
#   --notes-file FILE  Use release notes from FILE instead of CHANGELOG.md.
#   --dry-run          Show what would happen without changing Git or GitHub.
set -euo pipefail
cd "$(dirname "$0")/.."

usage() {
  sed -n '2,12p' "$0" | sed 's/^# \{0,1\}//'
}

DRAFT=0
DRY_RUN=0
NOTES_FILE=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --draft) DRAFT=1; shift ;;
    --publish) DRAFT=0; shift ;;
    --dry-run) DRY_RUN=1; shift ;;
    --notes-file)
      if [[ $# -lt 2 ]]; then
        echo "error: --notes-file needs a path" >&2
        exit 2
      fi
      NOTES_FILE="$2"
      shift 2
      ;;
    -h|--help) usage; exit 0 ;;
    *)
      echo "error: unknown argument: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

for tool in git python3; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "error: $tool is required" >&2
    exit 1
  fi
done

VERSION="$(python3 -c 'import json; print(json.load(open("mygo.json"))["version"])')"
TAG="desktop-v${VERSION}"
TITLE="Intunja Desktop ${VERSION}"
HEAD_SHA="$(git rev-parse HEAD)"

if ! git diff --quiet || ! git diff --cached --quiet; then
  if [[ "$DRY_RUN" == "1" ]]; then
    echo "warning: tracked changes are not committed; --dry-run only shows the plan." >&2
  else
    echo "error: commit or stash tracked changes before creating a release." >&2
    exit 1
  fi
fi
if git rev-parse -q --verify "refs/tags/${TAG}" >/dev/null 2>&1; then
  echo "error: local tag ${TAG} already exists." >&2
  exit 1
fi
if git ls-remote --exit-code --tags origin "refs/tags/${TAG}" >/dev/null 2>&1; then
  echo "error: remote tag ${TAG} already exists on origin." >&2
  exit 1
fi

TMP_NOTES=""
cleanup() {
  if [[ -n "$TMP_NOTES" ]]; then
    rm -f "$TMP_NOTES"
  fi
}
trap cleanup EXIT

if [[ -z "$NOTES_FILE" ]]; then
  TMP_NOTES="$(mktemp "${TMPDIR:-/tmp}/intunja-release-notes.XXXXXX")"
  python3 - "$VERSION" >"$TMP_NOTES" <<'PY'
import re
import sys

version = sys.argv[1]
text = open("CHANGELOG.md", encoding="utf-8").read()
start = re.search(rf"^## \[?{re.escape(version)}\]?.*$", text, re.M)
if not start:
    print(f"Intunja Desktop {version}")
    sys.exit(0)
rest = text[start.end():]
nxt = re.search(r"^## ", rest, re.M)
print(text[start.start(): start.end() + (nxt.start() if nxt else len(rest))].strip())
PY
  NOTES_FILE="$TMP_NOTES"
fi
if [[ ! -s "$NOTES_FILE" ]]; then
  echo "error: release notes file is missing or empty: $NOTES_FILE" >&2
  exit 1
fi

if [[ "$DRY_RUN" == "1" ]]; then
  echo "version: ${VERSION}"
  echo "tag: ${TAG} at ${HEAD_SHA}"
  echo "title: ${TITLE}"
  echo "notes: ${NOTES_FILE}"
  if [[ "$DRAFT" == "1" ]]; then
    echo "release: draft"
  else
    echo "release: published"
  fi
  exit 0
fi

if ! command -v gh >/dev/null 2>&1; then
  echo "error: GitHub CLI (gh) is required. Install it from https://cli.github.com/." >&2
  exit 1
fi
if ! gh auth status >/dev/null 2>&1; then
  echo "error: GitHub CLI is not signed in. Run: gh auth login" >&2
  exit 1
fi

git tag -a "$TAG" -m "Release $TAG"

# Create the release before pushing the tag, so the release workflow finds it
# and skips creating its own release.
RELEASE_ARGS=(release create "$TAG" --target "$HEAD_SHA" --title "$TITLE" --notes-file "$NOTES_FILE")
if [[ "$DRAFT" == "1" ]]; then
  RELEASE_ARGS+=(--draft)
fi
if ! gh "${RELEASE_ARGS[@]}"; then
  git tag -d "$TAG" >/dev/null
  echo "error: could not create GitHub release ${TAG}; local tag removed." >&2
  exit 1
fi

# Push the local annotated tag. --force handles the case where gh created a
# lightweight tag for the release first; it resolves to the same commit.
git push --force origin "$TAG"

echo "==> created ${TAG} (${TITLE})."
if [[ "$DRAFT" == "1" ]]; then
  echo "==> the release is a draft. The release workflow will publish it after builds finish."
else
  echo "==> the release is published. The release workflow will attach assets to it."
fi
