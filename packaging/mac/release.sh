#!/bin/sh
# release.sh — sign, notarize and package LucidType.app for distribution.
# Used by .github/workflows/release-mac.yml; runnable on a Mac too.
#
#   packaging/mac/release.sh check            fail loudly if a secret is missing
#   packaging/mac/release.sh sign APP         Developer ID + hardened runtime
#   packaging/mac/release.sh notarize APP     submit to Apple, wait, staple
#   packaging/mac/release.sh zip APP OUT.zip  the downloadable archive
#   packaging/mac/release.sh cleanup          delete the temporary keychain
#
# Secrets (environment variables; T.J.'s standard set, never stored here):
#   MAC_CERT_P12_BASE64          Developer ID Application certificate + key, .p12, base64
#   MAC_CERT_PASSWORD            password of that .p12
#   APPLE_ID                     Apple ID email used for notarization
#   APPLE_APP_SPECIFIC_PASSWORD  app-specific password for that Apple ID
#   APPLE_TEAM_ID                10-character Developer team ID
#
# Why the moving parts:
#   - Temporary keychain: a CI runner has no certificate. We import the .p12
#     into a throwaway keychain with a random password, so codesign can use it
#     without a password prompt, and delete it afterwards.
#   - Sign inside-out: the speech helper first, then the app. Signing the app
#     seals everything in it. --timestamp adds Apple's secure timestamp, which
#     notarization requires (ad-hoc local builds skip it).
#   - Notarization: Apple scans the zipped app and issues a ticket. --wait
#     blocks until done; we then check the status ourselves, because a
#     rejected ("Invalid") submission isn't always a failing exit code.
#   - Stapling attaches the ticket to the app, so Gatekeeper accepts it even
#     offline. The zip is made AFTER stapling, with ditto (keeps the bundle's
#     metadata and signature intact; plain `zip` can break it).
set -eu

HERE=$(cd "$(dirname "$0")" && pwd)
KEYCHAIN="${RUNNER_TEMP:-${TMPDIR:-/tmp}}/lucidtype-signing.keychain-db"
SECRETS="MAC_CERT_P12_BASE64 MAC_CERT_PASSWORD APPLE_ID APPLE_APP_SPECIFIC_PASSWORD APPLE_TEAM_ID"

# ::error:: makes GitHub show the message as a red annotation on the run.
die() { echo "::error::release-mac: $*" >&2; exit 1; }

check() {
  missing=""
  for name in $SECRETS; do
    eval "val=\${$name:-}"
    [ -n "$val" ] || missing="$missing $name"
  done
  if [ -n "$missing" ]; then
    die "missing secret(s):$missing. Add them under GitHub → Settings → Secrets and variables → Actions. The app was built but NOT signed, notarized or released."
  fi
  echo "release-mac: all signing secrets present"
}

identity() {
  security find-identity -v -p codesigning "$KEYCHAIN" | sed -n 's/.*"\(Developer ID Application:[^"]*\)".*/\1/p' | head -n 1
}

sign() {
  APP=$1
  check
  pw=$(openssl rand -hex 24)
  p12="${RUNNER_TEMP:-${TMPDIR:-/tmp}}/lucidtype-cert.p12"
  printf '%s' "$MAC_CERT_P12_BASE64" | base64 --decode > "$p12" || die "MAC_CERT_P12_BASE64 is not valid base64"
  security delete-keychain "$KEYCHAIN" 2>/dev/null || true
  security create-keychain -p "$pw" "$KEYCHAIN"
  security set-keychain-settings -lut 21600 "$KEYCHAIN"
  security unlock-keychain -p "$pw" "$KEYCHAIN"
  security import "$p12" -k "$KEYCHAIN" -P "$MAC_CERT_PASSWORD" -T /usr/bin/codesign >/dev/null \
    || { rm -f "$p12"; die "could not import the .p12 (wrong MAC_CERT_PASSWORD?)"; }
  rm -f "$p12"
  # Let codesign use the key without a GUI prompt.
  security set-key-partition-list -S apple-tool:,apple: -s -k "$pw" "$KEYCHAIN" >/dev/null
  # Add our keychain to the search list, keeping the existing ones (one
  # quoted path per line in the output of `security list-keychains`).
  set -- "$KEYCHAIN"
  while IFS= read -r k; do
    k=$(printf '%s' "$k" | sed 's/^[[:space:]]*"//; s/"[[:space:]]*$//')
    [ -n "$k" ] && set -- "$@" "$k"
  done <<KEYCHAINS
$(security list-keychains -d user)
KEYCHAINS
  security list-keychains -d user -s "$@"

  id=$(identity)
  [ -n "$id" ] || die "no 'Developer ID Application' certificate in MAC_CERT_P12_BASE64"
  echo "release-mac: signing with $id"
  codesign --force --timestamp --options runtime --keychain "$KEYCHAIN" --sign "$id" "$APP/Contents/MacOS/lucidtype-speech"
  codesign --force --timestamp --options runtime --keychain "$KEYCHAIN" --sign "$id" \
    --entitlements "$HERE/entitlements.plist" "$APP"
  codesign --verify --strict --verbose=2 "$APP"
}

notarize() {
  APP=$1
  check
  tmpzip="${RUNNER_TEMP:-${TMPDIR:-/tmp}}/LucidType-notarize.zip"
  ditto -c -k --keepParent "$APP" "$tmpzip"
  echo "release-mac: submitting to Apple notarization (usually 1-10 minutes)"
  out=$(xcrun notarytool submit "$tmpzip" --apple-id "$APPLE_ID" --password "$APPLE_APP_SPECIFIC_PASSWORD" \
    --team-id "$APPLE_TEAM_ID" --wait --output-format json) || die "notarytool submit failed: $out"
  rm -f "$tmpzip"
  status=$(printf '%s' "$out" | plutil -extract status raw -o - - 2>/dev/null || echo unknown)
  subid=$(printf '%s' "$out" | plutil -extract id raw -o - - 2>/dev/null || echo "")
  if [ "$status" != "Accepted" ]; then
    [ -n "$subid" ] && xcrun notarytool log "$subid" --apple-id "$APPLE_ID" \
      --password "$APPLE_APP_SPECIFIC_PASSWORD" --team-id "$APPLE_TEAM_ID" || true
    die "notarization status '$status' (submission $subid); Apple's log is above"
  fi
  xcrun stapler staple "$APP"
  xcrun stapler validate "$APP"
  spctl --assess --type execute --verbose=2 "$APP"
}

zip_app() {
  ditto -c -k --keepParent "$1" "$2"
  echo "release-mac: wrote $2 ($(wc -c < "$2" | tr -d ' ') bytes)"
}

cleanup() {
  security delete-keychain "$KEYCHAIN" 2>/dev/null || true
}

cmd=${1:-}
[ $# -gt 0 ] && shift
case "$cmd" in
  check) check ;;
  sign) [ $# = 1 ] || die "usage: release.sh sign APP"; sign "$1" ;;
  notarize) [ $# = 1 ] || die "usage: release.sh notarize APP"; notarize "$1" ;;
  zip) [ $# = 2 ] || die "usage: release.sh zip APP OUT.zip"; zip_app "$1" "$2" ;;
  cleanup) cleanup ;;
  *) sed -n '2,10p' "$0"; exit 2 ;;
esac
