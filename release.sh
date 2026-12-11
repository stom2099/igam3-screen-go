#!/usr/bin/env bash
# Builds dist/igam3-screen-go-installer-<version>.run: install.sh followed by a tar.gz of the binaries
# (linux amd64 + arm64). The .run file is all another machine needs: no Go, no Internet.
set -euo pipefail
cd "$(dirname "$0")"
VERSION=$(cat VERSION)
OUT=dist/igam3-screen-go-installer-$VERSION.run
STAGE=$(mktemp -d); trap 'rm -rf "$STAGE"' EXIT

for arch in amd64 arm64; do
    CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags="-s -w" -o "$STAGE/igam3-screen-go-$arch" .
done

mkdir -p dist
{ cat install.sh; echo "__PAYLOAD_BELOW__"; tar czf - -C "$STAGE" .; } > "$OUT"
chmod +x "$OUT"
ls -lh "$OUT"
