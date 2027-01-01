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

echo "==> core tests with race detector"
(cd core && go test -race ./...)

echo "==> desktop tests"
go test ./...

echo "==> all checks passed"
