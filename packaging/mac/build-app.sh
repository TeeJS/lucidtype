#!/bin/sh
# build-app.sh — assemble LucidType.app for macOS.
#
#   packaging/mac/build-app.sh [OUT_DIR] [--native]
#
# Produces OUT_DIR/LucidType.app (OUT_DIR defaults to build/):
#   Contents/Info.plist            packaging/mac/Info.plist, version filled in
#   Contents/MacOS/LucidType       Go app, universal (arm64 + x86_64) via lipo
#   Contents/MacOS/lucidtype-speech  Apple-speech helper (native/mac/build-speech.sh)
#   Contents/Resources/LucidType.icns  converted from the repo's icon.ico
# and signs it ad-hoc ("codesign -s -") with the hardened runtime, which is
# enough to run it on this Mac. Developer ID signing + notarization are CI's job.
#
# --native builds only this Mac's architecture (faster while developing).
#
# Environment:
#   GO_PKG   Go package to build (default ., the LucidType app itself)
#   VERSION  e.g. 0.2.0  (default: latest git tag without the "v"); plain
#            numbers only, because it goes into Info.plist
#   APP_VERSION  what the app's menu shows, when it differs from VERSION
#            (a beta: VERSION=0.4.2 APP_VERSION=0.4.2-beta.1)
#   BUILD   e.g. 57     (default: number of commits on HEAD)
#
# Why the moving parts:
#   - cgo + two architectures: each arch is a separate `go build` with
#     GOARCH and a clang that targets it; lipo then joins them into one file.
#   - MACOSX_DEPLOYMENT_TARGET matches LSMinimumSystemVersion (14.0), so the
#     C parts don't quietly require a newer macOS than the plist promises.
#   - Signing order: the helper first, then the app. Signing the app seals
#     everything inside it, so the inner files must already be final.
#   - --options runtime = the hardened runtime notarization requires. It
#     blocks the microphone unless entitlements.plist grants audio-input.
set -eu

HERE=$(cd "$(dirname "$0")" && pwd)
REPO=$(cd "$HERE/../.." && pwd)
OUT_DIR="$REPO/build"
NATIVE=0
for a in "$@"; do
  case "$a" in
    --native) NATIVE=1 ;;
    -h|--help) sed -n '2,15p' "$0"; exit 0 ;;
    *) OUT_DIR=$a ;;
  esac
done

GO_PKG=${GO_PKG:-.}
VERSION_FROM_ENV=${VERSION:-}
VERSION=${VERSION:-$(git -C "$REPO" describe --tags --abbrev=0 2>/dev/null | sed 's/^v//')}
VERSION=${VERSION:-0.0.0}
# The version the app shows in its menu (version.go). A tagged or VERSION=
# build shows that number. A test build off a tag shows the NEXT release
# plus "-dev", the same as Windows test builds. Bump NEXT_VERSION after
# each release.
NEXT_VERSION=0.4.2
GOVERSION=${APP_VERSION:-$VERSION}
if [ -z "${VERSION_FROM_ENV:-}" ] && ! git -C "$REPO" describe --tags --exact-match >/dev/null 2>&1; then
    GOVERSION="$NEXT_VERSION-dev"
fi
BUILD=${BUILD:-$(git -C "$REPO" rev-list --count HEAD 2>/dev/null || echo 1)}
export MACOSX_DEPLOYMENT_TARGET=14.0

APP="$OUT_DIR/LucidType.app"
MACOS="$APP/Contents/MacOS"
RES="$APP/Contents/Resources"
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

echo "build-app: LucidType $VERSION ($BUILD) from $GO_PKG"
rm -rf "$APP"
mkdir -p "$MACOS" "$RES"

# 1. Go app, one build per architecture.
if [ "$NATIVE" = 1 ]; then
  case $(uname -m) in arm64) GOARCHES=arm64 ;; *) GOARCHES=amd64 ;; esac
else
  GOARCHES="arm64 amd64"
fi
set --                          # the per-arch binaries, as a list safe for spaces in paths
for goarch in $GOARCHES; do
  case $goarch in arm64) carch=arm64 ;; amd64) carch=x86_64 ;; esac
  echo "build-app: go build ($goarch)"
  (cd "$REPO" && CGO_ENABLED=1 GOOS=darwin GOARCH=$goarch CC="xcrun clang -arch $carch" \
    go build -trimpath -ldflags="-s -w -X main.version=$GOVERSION" -o "$TMP/LucidType.$goarch" "$GO_PKG")
  set -- "$@" "$TMP/LucidType.$goarch"
done
xcrun lipo -create "$@" -output "$MACOS/LucidType"

# 2. Speech helper, same architectures.
if [ "$NATIVE" = 1 ]; then
  "$REPO/native/mac/build-speech.sh" "$MACOS"
else
  "$REPO/native/mac/build-speech.sh" "$MACOS" --universal
fi

# 3. Info.plist with the version filled in.
sed -e "s/__VERSION__/$VERSION/" -e "s/__BUILD__/$BUILD/" "$HERE/Info.plist" > "$APP/Contents/Info.plist"
plutil -lint -s "$APP/Contents/Info.plist"
printf 'APPL????' > "$APP/Contents/PkgInfo"

# 4. Icon: the repo's icon.ico (32x32) as an .icns.
ICONSET="$TMP/LucidType.iconset"
mkdir -p "$ICONSET"
sips -s format png "$REPO/icon.ico" --out "$ICONSET/icon_32x32.png" >/dev/null
cp "$ICONSET/icon_32x32.png" "$ICONSET/icon_16x16@2x.png"
sips -z 16 16 "$ICONSET/icon_32x32.png" --out "$ICONSET/icon_16x16.png" >/dev/null
iconutil -c icns "$ICONSET" -o "$RES/LucidType.icns"

# 5. Sign ad-hoc: helper first, then the app.
# SIGN_ID: "-" (default) signs ad-hoc. A real identity, e.g.
#   SIGN_ID="Developer ID Application: Thomas Schmitz (6JAQ2U3T48)"
# is needed to TEST permissions: macOS 27 silently ignores Accessibility /
# keystroke-permission requests from ad-hoc apps (no prompt, not listed),
# and a stable identity keeps a granted permission across rebuilds.
SIGN_ID=${SIGN_ID:--}
codesign --force --options runtime --timestamp=none --sign "$SIGN_ID" "$MACOS/lucidtype-speech"
codesign --force --options runtime --timestamp=none --entitlements "$HERE/entitlements.plist" --sign "$SIGN_ID" "$APP"
codesign --verify --strict "$APP"

echo "build-app: built $APP ($(lipo -archs "$MACOS/LucidType"))"
