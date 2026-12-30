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
  if [[ "$plat" == darwin-* ]]; then
    mkdir -p "$stage/WoWSync.app/Contents/MacOS" "$stage/WoWSync.app/Contents/Resources"
    if [[ -f "$stage/wowsync-gui" ]]; then mv "$stage/wowsync-gui" "$stage/WoWSync.app/Contents/MacOS/wowsync-gui"; fi
    cat > "$stage/WoWSync.app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleDisplayName</key><string>WoWSync</string>
<key>CFBundleExecutable</key><string>wowsync-gui</string>
<key>CFBundleIdentifier</key><string>com.dlarmor.wowsync</string>
<key>CFBundleName</key><string>WoWSync</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleVersion</key><string>${VERSION#v}</string>
<key>CFBundleShortVersionString</key><string>${VERSION#v}</string>
</dict></plist>
PLIST
  elif [[ "$plat" == windows-amd64 ]]; then
    :
  fi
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
