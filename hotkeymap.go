// hotkeymap.go: convert human-friendly hotkey names (from config.json) to
// the OS hotkey library's Modifier and Key values.
//
// We keep these tables in one place so the settings GUI (settings.go) and
// the hotkey-registration code (main.go) agree on what's valid. If a user
// hand-edits config.json with a key name we don't recognize, ParseKey
// returns an error and the app logs it instead of crashing.
//
// Friendly names also serve as the source of truth for the settings GUI's
// dropdowns — the GUI iterates AllowedKeys / AllowedModifiers to build
// its lists.
//
// The name → code tables (modifierByName, keyByName), the hotkey type and
// its registration are per OS: hotkey_windows.go / hotkey_darwin.go. The
// stored names are the same everywhere (a config moves between PCs); a Mac
// just shows Alt as Option and Win as Cmd (modifierLabel).

package main

import (
	"fmt"
	"strings"
)

// AllowedModifiers is the ordered list of modifier names the settings GUI
// surfaces as checkboxes. The order matches modifierByName above.
var AllowedModifiers = []string{"Ctrl", "Alt", "Shift", "Win"}

// AllowedKeys is the ordered display list for the settings GUI dropdown.
// Order is "natural" for human scanning: punctuation/space first, then
// letters A-Z, digits 0-9, then F-keys.
var AllowedKeys = func() []string {
	out := []string{"Backtick", "Space"}
	for c := byte('A'); c <= 'Z'; c++ {
		out = append(out, string(c))
	}
	for i := 0; i < 10; i++ {
		out = append(out, fmt.Sprintf("%d", i))
	}
	for i := 1; i <= 12; i++ {
		out = append(out, fmt.Sprintf("F%d", i))
	}
	return out
}()

// ParseModifiers turns []string{"Ctrl","Shift"} into the matching slice of
// hotkeyMod values. Case-insensitive. Returns an error on the first
// unrecognized name (no partial parsing — better to fail loudly).
func ParseModifiers(names []string) ([]hotkeyMod, error) {
	mods := make([]hotkeyMod, 0, len(names))
	for _, n := range names {
		m, ok := modifierByName[strings.ToLower(strings.TrimSpace(n))]
		if !ok {
			return nil, fmt.Errorf("unknown modifier %q (valid: %s)", n, strings.Join(AllowedModifiers, ", "))
		}
		mods = append(mods, m)
	}
	return mods, nil
}

// ParseKey turns a friendly key name into a hotkeyKey. Case-insensitive.
func ParseKey(name string) (hotkeyKey, error) {
	k, ok := keyByName[strings.ToLower(strings.TrimSpace(name))]
	if !ok {
		return 0, fmt.Errorf("unknown key %q", name)
	}
	return k, nil
}

// HotkeyDisplay formats a hotkey for the log / tooltip ("Ctrl+Shift+`").
// Pure cosmetic — the registration uses the parsed values directly.
func HotkeyDisplay(mods []string, key string) string {
	if len(mods) == 0 {
		return key
	}
	labels := make([]string, len(mods))
	for i, m := range mods {
		labels[i] = modifierLabel(m) // the name itself, except on a Mac
	}
	return strings.Join(labels, "+") + "+" + key
}
