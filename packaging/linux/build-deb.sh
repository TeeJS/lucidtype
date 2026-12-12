#!/usr/bin/env bash
# Builds LucidType's .deb from an already-built binary.
#
#   VERSION=0.4.0 packaging/linux/build-deb.sh build/lucidtype
#
# Output: build/lucidtype_<version>_amd64.deb
set -euo pipefail

BIN="${1:?usage: VERSION=x.y.z build-deb.sh <path to the lucidtype binary>}"
VERSION="${VERSION:?set VERSION, e.g. VERSION=0.4.0}"
HERE="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(cd "$HERE/../.." && pwd)"
ID=io.github.TeeJS.LucidType
PKG="$ROOT/build/deb"

rm -rf "$PKG"
install -Dm755 "$BIN"                              "$PKG/usr/bin/lucidtype"
install -Dm644 "$HERE/$ID.desktop"                 "$PKG/usr/share/applications/$ID.desktop"
install -Dm644 "$ROOT/icon.png"                    "$PKG/usr/share/icons/hicolor/256x256/apps/$ID.png"
install -Dm644 "$HERE/70-lucidtype-uinput.rules"   "$PKG/usr/lib/udev/rules.d/70-lucidtype-uinput.rules"
# The "Fix typing access" button: a root helper that only pkexec may start.
install -Dm755 "$HERE/grant-uinput.sh"             "$PKG/usr/libexec/lucidtype/grant-uinput"
install -Dm644 "$HERE/$ID.grant-uinput.policy"     "$PKG/usr/share/polkit-1/actions/$ID.grant-uinput.policy"
install -Dm644 "$ROOT/LICENSE"                     "$PKG/usr/share/doc/lucidtype/copyright"
install -d "$PKG/usr/lib/modules-load.d"
echo uinput > "$PKG/usr/lib/modules-load.d/lucidtype.conf"

install -d "$PKG/DEBIAN"
SIZE="$(du -sk "$PKG/usr" | cut -f1)"
cat > "$PKG/DEBIAN/control" <<CONTROL
Package: lucidtype
Version: $VERSION
Architecture: amd64
Maintainer: T.J. Schmitz <noreply@github.com>
Installed-Size: $SIZE
Depends: libc6, libgl1, libegl1, libwayland-client0, libxkbcommon0, libpulse0, xdg-desktop-portal, xdg-desktop-portal-kde | xdg-desktop-portal-gnome | xdg-desktop-portal-gtk
Recommends: pkexec | policykit-1
Section: utils
Priority: optional
Homepage: https://github.com/TeeJS/lucidtype
Description: Dictation: hold a hotkey, speak, and your words are typed
 LucidType records while you hold a hotkey, turns your speech into text on
 your own speech server, and pastes it where you are working. It can also
 clean up or rewrite selected text with an AI of your choice.
CONTROL

# After install: load the virtual-keyboard driver and apply the access rule
# now, so pasting works without a reboot.
cat > "$PKG/DEBIAN/postinst" <<'POSTINST'
#!/bin/sh
set -e
if [ "$1" = configure ]; then
    modprobe uinput 2>/dev/null || true
    if command -v udevadm >/dev/null 2>&1; then
        udevadm control --reload 2>/dev/null || true
        # Both forms: "change" is what 0.4.0 and 0.4.1 ran; "add" is when
        # logind applies the uaccess permission to a device new to a seat.
        # Which one a fresh machine needs is not proven, so run both.
        udevadm trigger --action=change --sysname-match=uinput 2>/dev/null || true
        udevadm trigger --action=add --subsystem-match=misc --sysname-match=uinput 2>/dev/null || true
    fi
    if command -v update-desktop-database >/dev/null 2>&1; then
        update-desktop-database -q /usr/share/applications 2>/dev/null || true
    fi
    if command -v gtk-update-icon-cache >/dev/null 2>&1; then
        gtk-update-icon-cache -q /usr/share/icons/hicolor 2>/dev/null || true
    fi
fi
POSTINST
chmod 755 "$PKG/DEBIAN/postinst"

OUT="$ROOT/build/lucidtype_${VERSION}_amd64.deb"
dpkg-deb --root-owner-group --build "$PKG" "$OUT" >/dev/null
echo "$OUT"
