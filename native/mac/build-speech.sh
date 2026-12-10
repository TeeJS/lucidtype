#!/bin/sh
# build-speech.sh — compile LucidType's Apple-speech helper (speech-server.swift)
# into the app bundle, as Contents/MacOS/lucidtype-speech.
#
#   native/mac/build-speech.sh [OUT_DIR] [--universal]
#
# OUT_DIR defaults to build/LucidType.app/Contents/MacOS (created if missing).
# --universal builds arm64 + x86_64 and joins them with lipo (for releases);
# the default builds only this Mac's architecture (faster, for development).
#
# Why each piece (ported from Bedrock Panel's build-mac-helpers.js):
#   - xcrun swiftc: a bare swiftc can't find the macOS SDK ("unable to load
#     standard library"); xcrun points it at the Command Line Tools' SDK.
#   - -parse-as-library: the helper uses @main instead of top-level code.
#   - -sectcreate __TEXT __info_plist: embeds speech-server.plist INSIDE the
#     binary. macOS kills any process that asks for speech recognition
#     without a usage string in its OWN Info.plist, even inside an app bundle.
#   - codesign -s -: Apple Silicon refuses to run unsigned executables, and a
#     lipo output may lose the linker's ad-hoc signature. A release build
#     re-signs it with the real certificate along with the app.
#
# Needs the Xcode Command Line Tools (xcode-select --install). Takes about a
# minute per architecture.
set -eu

HERE=$(cd "$(dirname "$0")" && pwd)
REPO=$(cd "$HERE/../.." && pwd)
OUT_DIR="$REPO/build/LucidType.app/Contents/MacOS"
UNIVERSAL=0
for a in "$@"; do
  case "$a" in
    --universal) UNIVERSAL=1 ;;
    -h|--help) sed -n '2,10p' "$0"; exit 0 ;;
    *) OUT_DIR=$a ;;
  esac
done

NAME=lucidtype-speech          # must match speech.HelperName in internal/mac/speech
MIN_MACOS=14.0                 # loads on 14+; the option is only offered on 26+ (speech.Available)
SRC="$HERE/speech-server.swift"
LIB="$HERE/lib/Common.swift"
PLIST="$HERE/speech-server.plist"
OUT="$OUT_DIR/$NAME"

xcrun -f swiftc >/dev/null 2>&1 || { echo "build-speech: swiftc not found; run: xcode-select --install" >&2; exit 1; }
mkdir -p "$OUT_DIR"

if [ "$UNIVERSAL" = 1 ]; then
  ARCHES="arm64 x86_64"
else
  ARCHES=$(uname -m)
fi

set --                          # the per-arch files, as a list safe for spaces in paths
for arch in $ARCHES; do
  slice="$OUT"
  [ "$UNIVERSAL" = 1 ] && slice="$OUT.$arch"
  echo "build-speech: compiling $NAME ($arch)"
  xcrun swiftc -O -parse-as-library -target "$arch-apple-macos$MIN_MACOS" \
    -o "$slice" "$SRC" "$LIB" \
    -Xlinker -sectcreate -Xlinker __TEXT -Xlinker __info_plist -Xlinker "$PLIST"
  set -- "$@" "$slice"
done

if [ "$UNIVERSAL" = 1 ]; then
  xcrun lipo -create "$@" -output "$OUT"
  rm -f "$@"
fi

codesign --force --sign - "$OUT"
echo "build-speech: built $OUT ($(wc -c < "$OUT" | tr -d ' ') bytes)"
