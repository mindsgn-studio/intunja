#!/usr/bin/env bash
# Hermetic tests for scripts/release-decide.sh using a throwaway git repo
# and a local bare remote (no network). Run via scripts/test.sh or directly.
set -u
cd "$(dirname "$0")/.." || exit 1
DECIDE="$PWD/scripts/release-decide.sh"

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
export GIT_AUTHOR_NAME="Release Test" GIT_AUTHOR_EMAIL="release-test@example.invalid"
export GIT_COMMITTER_NAME="Release Test" GIT_COMMITTER_EMAIL="release-test@example.invalid"
export RELEASE_DECIDE_REPO="$WORK/repo"

git init -q -b main "$WORK/repo"
git init -q --bare "$WORK/remote.git"
git -C "$WORK/repo" remote add origin "$WORK/remote.git"

commit_version() { # version-or-"none"
  if [[ "$1" == "none" ]]; then
    git -C "$WORK/repo" rm -q mygo.json
  else
    printf '{\n  "name": "Intunja",\n  "version": "%s"\n}\n' "$1" > "$WORK/repo/mygo.json"
    git -C "$WORK/repo" add mygo.json
  fi
  git -C "$WORK/repo" commit -q --allow-empty -m "test: $1"
  git -C "$WORK/repo" rev-parse HEAD
}

FAILURES=0
check() { # name expected-substring actual
  if [[ "$3" == *"$2"* ]]; then echo "PASS: $1"; else echo "FAIL: $1 — expected [$2] in: $3"; FAILURES=$((FAILURES + 1)); fi
}
decide() { out="$("$DECIDE" "$@" 2>&1)"; echo "exit:$? $out"; }

SHA100="$(commit_version 1.0.0)"
SHA100B="$(commit_version 1.0.0)"   # second commit, same version
SHA101="$(commit_version 1.0.1)"
SHA102="$(commit_version 1.0.2)"
git -C "$WORK/repo" push -q origin main

ZERO="0000000000000000000000000000000000000000"

out="$(decide "$SHA100" "$SHA100B" origin)"; check "unchanged version skips" "release=false" "$out"; check "unchanged reason" "reason=version-unchanged" "$out"
out="$(decide "$SHA100" "$SHA101" origin)";  check "bumped version releases" "release=true" "$out"; check "tag name" "tag=desktop-v1.0.1" "$out"; check "version out" "version=1.0.1" "$out"
out="$(decide "$ZERO" "$SHA102" origin)";    check "zero before (new branch) releases when untagged" "release=true" "$out"
out="$(decide "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef" "$SHA102" origin)"; check "unknown before releases when untagged" "release=true" "$out"

git -C "$WORK/repo" tag -a desktop-v1.0.1 -m "test release" "$SHA101"
git -C "$WORK/repo" push -q origin desktop-v1.0.1
out="$(decide "$SHA100" "$SHA101" origin)";  check "existing tag skips" "release=false" "$out"; check "existing tag reason" "reason=tag-exists" "$out"

SHA_NONE="$(commit_version none)"
out="$(decide "$SHA102" "$SHA_NONE" origin)"
if [[ "$out" == *"exit:"[1-9]* ]]; then echo "PASS: missing mygo.json at head fails"; else echo "FAIL: missing mygo.json at head should fail, got: $out"; FAILURES=$((FAILURES + 1)); fi

echo "failures: $FAILURES"
[[ "$FAILURES" == 0 ]]
