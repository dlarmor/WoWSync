#!/usr/bin/env bash
set -euo pipefail

VERSION="${1:-dev}"
BIN_DIR="${2:-bin}"
DIST_DIR="${3:-dist}"

rm -rf "$DIST_DIR"
mkdir -p "$DIST_DIR"

for plat in linux-amd64 darwin-amd64 darwin-arm64 windows-amd64; do
  stage="$DIST_DIR/wowsync-${VERSION}-${plat}"
  mkdir -p "$stage"
  cp -R "$BIN_DIR/$plat/." "$stage/"
  cp README.md docs/RELEASE.md "$stage/"
  if [[ "$plat" == "windows-amd64" ]]; then
    (cd "$DIST_DIR" && zip -qr "wowsync-${VERSION}-${plat}.zip" "wowsync-${VERSION}-${plat}")
  else
    tar -czf "$DIST_DIR/wowsync-${VERSION}-${plat}.tar.gz" -C "$DIST_DIR" "wowsync-${VERSION}-${plat}"
  fi
  rm -rf "$stage"
done

(cd "$DIST_DIR" && shasum -a 256 wowsync-* > SHA256SUMS)
echo "Packaged into $DIST_DIR:"
ls -lh "$DIST_DIR"
