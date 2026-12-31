#!/usr/bin/env bash
# Builds the downloads for one version into dist/. Usage: scripts/build-release.sh v0.1.0
set -euo pipefail
version=${1:?version, like v0.1.0}
rm -rf dist && mkdir dist
for target in darwin/arm64 darwin/amd64 linux/amd64 linux/arm64; do
  name="reviewtour-${target%/*}-${target#*/}"
  mkdir "dist/$name"
  CGO_ENABLED=0 GOOS=${target%/*} GOARCH=${target#*/} go build -trimpath -ldflags "-s -w -X main.version=$version" -o "dist/$name/reviewtour" ./cmd/reviewtour
  cp LICENSE README.md "dist/$name/"
  tar -C "dist/$name" -czf "dist/$name.tar.gz" reviewtour LICENSE README.md
  rm -r "dist/$name"
done
cd dist
if command -v sha256sum >/dev/null; then sha256sum ./*.tar.gz; else shasum -a 256 ./*.tar.gz; fi | sed 's# \*\{0,1\}\./#  #;s#   *#  #' > checksums.txt
cat checksums.txt
