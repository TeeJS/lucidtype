//go:build windows

// hotkey_windows.go: the Windows hotkey tables and type, used by hotkeymap.go
// and main.go. Registration is golang.design/x/hotkey (RegisterHotKey).

package main

import (
	"errors"
	"fmt"
	"strings"
	"syscall"

	"golang.design/x/hotkey"
)

// The hotkey library's types, under the names the shared code uses.
type (
	hotkeyMod      = hotkey.Modifier
	hotkeyKey      = hotkey.Key
	platformHotkey = hotkey.Hotkey
)

// newPlatformHotkey makes (but doesn't register) a hotkey.
func newPlatformHotkey(mods []hotkeyMod, key hotkeyKey) *platformHotkey {
	return hotkey.New(mods, key)
}

// registerPlatformHotkey claims the chord system-wide.
func registerPlatformHotkey(hk *platformHotkey) error {
	if nativeHotkeysBlocked() {
		return errNativeHotkeysBlocked
	}
	return hk.Register()
}

// osName is how messages name the operating system.
// namePlatformHotkey: Windows hotkeys are just a key combination.
func namePlatformHotkey(*platformHotkey, string) {}

const osName = "Windows"

// pasteKeyName is the paste key as the user knows it. pasteFailuresToldByOS:
// the Mac paste code shows its own notices (permissions), Windows has none.
const (
	pasteKeyName          = "Ctrl+V"
	pasteFailuresToldByOS = false
)

// isHotkeyInUse reports whether a registration error means the chord is
// already taken. RegisterHotKey fails with ERROR_HOTKEY_ALREADY_REGISTERED
// (1409) when any program, LucidType included, already has the chord.
func isHotkeyInUse(err error) bool { return errors.Is(err, syscall.Errno(1409)) }

// reregisterOffUIThread: Windows re-registers in place (see hotkeys.go).
const reregisterOffUIThread = false

// unregisterPlatformHotkey releases the chord (golang.design handles its
// own thread on Windows).
func unregisterPlatformHotkey(hk *platformHotkey) error {
	if nativeHotkeysBlocked() {
		return errNativeHotkeysBlocked
	}
	return hk.Unregister()
}

// modifierLabel is how a stored modifier name is shown: as-is on Windows.
func modifierLabel(name string) string { return name }

// modifierByName maps lowercased modifier names to hotkey.Modifier values.
// Sorted by typical preference order: Ctrl > Alt > Shift > Win.
var modifierByName = map[string]hotkey.Modifier{
	"ctrl":  hotkey.ModCtrl,
	"alt":   hotkey.ModAlt,
	"shift": hotkey.ModShift,
	"win":   hotkey.ModWin,
}

// keyByName maps lowercased key names to hotkey.Key values. The Win32
// virtual-key codes are stable across Windows versions — the OEM range
// (0xBA–0xDF) covers punctuation that varies by keyboard layout, which
// is why we name them friendly-style here ("Backtick" not "VK_OEM_3").
//
// Letters A–Z map to ASCII codes 0x41–0x5A; digits 0–9 to 0x30–0x39.
// F1–F12 are 0x70–0x7B. Space is 0x20.
var keyByName = func() map[string]hotkey.Key {
	m := map[string]hotkey.Key{
		"space":    hotkey.KeySpace,
		"backtick": 0xC0, // VK_OEM_3 — `~ key, not in the hotkey package's public Keys
		"`":        0xC0, // accept the literal too, for hand-editors
	}
	// Letters
	for i, name := byte(0), byte('A'); name <= 'Z'; i, name = i+1, name+1 {
		m[strings.ToLower(string(name))] = hotkey.Key(0x41 + i)
	}
	// Digits
	for i := 0; i < 10; i++ {
		m[fmt.Sprintf("%d", i)] = hotkey.Key(0x30 + i)
	}
	// Function keys F1–F12
	for i := 1; i <= 12; i++ {
		m[strings.ToLower(fmt.Sprintf("F%d", i))] = hotkey.Key(0x70 + i - 1)
	}
	return m
}()
