#!/usr/bin/env bash
# Called by cli/gh-extension-precompile with GOOS/GOARCH set; writes dist/<os>-<arch>.
set -euo pipefail
mkdir -p dist
go build -trimpath -ldflags "-s -w -X main.version=${GITHUB_REF_NAME:-dev}" -o "dist/${GOOS}-${GOARCH}${EXT:-}" ./cmd/reviewtour
