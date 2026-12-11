//go:build darwin

// hotkey_darwin.go: the macOS hotkey tables and type, used by hotkeymap.go
// and main.go. Registration is Carbon's RegisterEventHotKey, through
// internal/mac/hotkey: the same system-wide hotkey mechanism Mac apps have
// used for decades. It needs no permission (unlike a keyboard monitor).
package main

import (
	"strings"

	"fyne.io/fyne/v2"

	machotkey "github.com/TeeJS/lucidtype/internal/mac/hotkey"
)

// The hotkey package's types, under the names the shared code uses.
type (
	hotkeyMod      = machotkey.Modifier
	hotkeyKey      = machotkey.Key
	platformHotkey = machotkey.Hotkey
)

// modifierByName keeps the stored names (so a config.json works on both
// OSes) and maps each to the key in the same spot on a Mac keyboard: Alt is
// Option, and the Windows key is Command.
var modifierByName = map[string]hotkeyMod{
	"ctrl":  machotkey.ModCtrl,
	"alt":   machotkey.ModOption,
	"shift": machotkey.ModShift,
	"win":   machotkey.ModCmd,
}

// keyByName covers exactly the names in AllowedKeys (plus the literal "`"),
// using Mac key codes. The codes are key POSITIONS on the keyboard, so
// "Backtick" is the key left of 1 whatever the layout.
var keyByName = func() map[string]hotkeyKey {
	m := map[string]hotkeyKey{}
	for _, name := range append([]string{"`"}, AllowedKeys...) {
		if k, ok := machotkey.LookupKey(name); ok {
			m[strings.ToLower(name)] = k
		}
	}
	return m
}()

// newPlatformHotkey makes (but doesn't register) a hotkey.
func newPlatformHotkey(mods []hotkeyMod, key hotkeyKey) *platformHotkey {
	return machotkey.New(mods, key)
}

// registerPlatformHotkey claims the chord system-wide. Carbon wants this on
// the main thread, which Fyne owns, so we ask Fyne to run it there and wait.
// (The callers are background goroutines, never Fyne's thread, so waiting
// can't deadlock.)
func registerPlatformHotkey(hk *platformHotkey) error {
	if nativeHotkeysBlocked() {
		return errNativeHotkeysBlocked
	}
	var err error
	fyne.DoAndWait(func() { err = hk.Register() })
	return err
}

// reregisterOffUIThread: the Mac re-registers in the background, because
// (un)registering needs Fyne's thread, which the caller is usually holding.
const reregisterOffUIThread = true

// unregisterPlatformHotkey releases the chord on the main thread too, the
// same as registering (Carbon event hotkeys belong to the main run loop).
// Called from a hotkey goroutine, never from Fyne's thread.
func unregisterPlatformHotkey(hk *platformHotkey) error {
	if nativeHotkeysBlocked() {
		return errNativeHotkeysBlocked
	}
	var err error
	fyne.DoAndWait(func() { err = hk.Unregister() })
	return err
}

// osName is how messages name the operating system.
// namePlatformHotkey: Mac hotkeys are just a key combination.
func namePlatformHotkey(*platformHotkey, string) {}

const osName = "macOS"

// pasteKeyName is the paste key as the user knows it. pasteFailuresToldByOS:
// paster_darwin.go already tells the user why a paste was blocked.
const (
	pasteKeyName          = "⌘V"
	pasteFailuresToldByOS = true
)

// isHotkeyInUse: macOS (Carbon's RegisterEventHotKey, internal/mac/hotkey)
// refuses only a chord THIS process already holds; another app holding it
// doesn't make registration fail (both apps then fire). So "in use by
// another program" never applies here; any refusal shows as a plain failure.
func isHotkeyInUse(error) bool { return false }

// modifierLabel shows a stored modifier name the Mac way.
func modifierLabel(name string) string {
	switch name {
	case "Alt":
		return "Option"
	case "Win":
		return "Cmd"
	}
	return name
}
