#!/bin/bash
# LucidType: give the logged-in user access to /dev/uinput again.
#
# Run only through pkexec (see io.github.TeeJS.LucidType.grant-uinput.policy),
# after the person has typed an administrator password. Installed by the .deb
# to /usr/libexec/lucidtype/grant-uinput, root:root 0755. LucidType's
# "Fix typing access" button (Settings > General) is what starts it.
#
# It does what the package's own install step does: load the virtual-keyboard
# driver if it isn't loaded, and ask udev to apply the access rule to
# /dev/uinput again. Access stays session-managed (uaccess): logind gives it to
# the user at the desk and takes it away at logout. No ACL is set by hand, no
# group is changed, nothing persists for the account.
#
# Takes no arguments. Reads nothing from the caller but PKEXEC_UID, and only to
# confirm that a real, non-root user asked.
#
# Exit codes: 0 done; 10 this file or a parent directory is not root-owned and
#             root-only writable; 11 PKEXEC_UID missing or not a real non-root
#             user; 12 an argument was given; 13 the trigger or settle failed.
set -u
PATH=/usr/sbin:/usr/bin:/sbin:/bin
SELF_EXPECTED=/usr/libexec/lucidtype/grant-uinput
ROOT_UID=0
STAT=/usr/bin/stat
GETENT=/usr/bin/getent
READLINK=/usr/bin/readlink
UDEVADM=/usr/bin/udevadm
MODPROBE=modprobe

[ "$#" -eq 0 ] || exit 12

uid="${PKEXEC_UID-}"
case "$uid" in ''|*[!0-9]*) exit 11 ;; esac
[ "$uid" -ne "$ROOT_UID" ] || exit 11
"$GETENT" passwd "$uid" >/dev/null 2>&1 || exit 11

# The file that is running must be the installed one, not a copy or a symlink
# to something else.
[ "$("$READLINK" -f -- "$0")" = "$SELF_EXPECTED" ] || exit 10

# Every link of the chain, from the file up to /: owned by root, no write bit
# for group or other, not a symlink. A directory someone else can write to
# would let them swap this file.
p="$SELF_EXPECTED"
while :; do
  [ ! -L "$p" ] || exit 10
  read -r owner mode < <("$STAT" -c '%u %a' -- "$p") || exit 10
  [ "$owner" -eq "$ROOT_UID" ] || exit 10
  [ $(( 8#$mode & 8#022 )) -eq 0 ] || exit 10
  [ "$p" != / ] || break
  p="$(dirname -- "$p")"
done

# The driver may simply not be loaded (best effort: it can also be built in).
"$MODPROBE" uinput >/dev/null 2>&1 || true
"$UDEVADM" control --reload-rules >/dev/null 2>&1 || true
# Both forms, as the package's install step does: "change", then "add" (when
# logind applies the uaccess permission to a device new to a seat).
"$UDEVADM" trigger --action=change --sysname-match=uinput >/dev/null 2>&1 || true
"$UDEVADM" trigger --action=add --subsystem-match=misc --sysname-match=uinput || exit 13
"$UDEVADM" settle --timeout=5 || exit 13
exit 0
