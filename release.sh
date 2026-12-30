#!/usr/bin/env bash
set -euo pipefail
version=${1:?Supply a version such as v0.1.0}
mkdir -p dist
for arch in amd64 arm64; do
  CGO_ENABLED=0 GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$version" -o dist/byteterrain .
  tar -czf "dist/byteterrain_linux_$arch.tar.gz" README.md LICENSE -C dist byteterrain
done
rm dist/byteterrain
(cd dist && sha256sum byteterrain_linux_{amd64,arm64}.tar.gz > SHA256SUMS)
