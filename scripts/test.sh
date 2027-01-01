#!/usr/bin/env bash
# Run the full local verification suite for the CLI, core engine and desktop app.
set -euo pipefail
cd "$(dirname "$0")/.."

echo "==> gofmt"
test -z "$(gofmt -l cmd internal)"
test -z "$(cd core && gofmt -l .)"

echo "==> go vet (core)"
(cd core && go vet ./...)

echo "==> go vet (desktop)"
go vet ./...

echo "==> mygo vet (native UI)"
go tool mygo vet

echo "==> release decision shell tests"
./scripts/release-decide_test.sh

echo "==> auto-release workflow checks"
python3 - <<'PY'
import pathlib, re
auto = pathlib.Path(".github/workflows/auto-release.yml").read_text()
m = re.search(r"\n  tag:\n(.*?)(?=\n  [a-z-]+:\n|\Z)", auto, re.S)
assert m, "auto-release tag job not found"
job = m.group(1)
for needle in ("contents: write", "actions: write", 'git config user.name "mindsgn"', 'git config user.email "zookid@protonmail.com"', 'git push origin "$TAG"', "gh workflow run release.yml"):
    assert needle in job, f"auto-release tag job missing: {needle}"
rel = pathlib.Path(".github/workflows/release.yml").read_text()
assert "workflow_dispatch:" in rel, "release.yml must allow workflow_dispatch"
# Releases are created published, not drafts.
assert "--draft" not in job, "auto-release tag job must not create a draft release"
for line in rel.splitlines():
    if "release create" in line:
        assert "--draft" not in line, f"release.yml must not create draft releases: {line}"
# Publishing a published-from-start release still runs checksums; its gh
# calls need an explicit repo (the job has no checkout to infer it from).
pub = re.search(r"\n  desktop-publish:\n(.*?)(?=\n  [a-z-]+:\n|\Z)", rel, re.S)
assert pub and "GH_REPO:" in pub.group(1), "desktop-publish must set GH_REPO for gh release commands"
# A published release creation already creates the tag ref; only push a
# tag that is still missing.
assert 'ls-remote --exit-code --tags origin' in job, "tag push must skip an already-existing tag"
# Apps built darwin/universal (scripts/build-release.sh) embed the feed
# update-darwin-universal.json; per-arch apps embed update-darwin-<arch>.json.
# CI must publish manifests for every flavor or the others 404 on update check.
assert 'platform: "darwin/universal,darwin/arm64,darwin/amd64"' in rel, "macOS build must include darwin/universal"
print("auto-release workflow checks passed")
PY

echo "==> changelog checks"
python3 - <<'PY'
import json, pathlib
version = json.load(open("mygo.json"))["version"]
text = pathlib.Path("CHANGELOG.md").read_text()
assert f"## [{version}]" in text, f"CHANGELOG.md has no section for {version}"
print(f"CHANGELOG.md has a section for {version}")
PY

echo "==> core tests with race detector"
(cd core && go test -race ./...)

echo "==> desktop tests"
go test ./...

echo "==> all checks passed"
