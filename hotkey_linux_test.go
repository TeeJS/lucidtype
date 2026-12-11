//go:build linux

package main

import (
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestPortalTrigger(t *testing.T) {
	for _, c := range []struct {
		mods []string
		key  string
		want string
	}{
		{[]string{"Ctrl"}, "Backtick", "CTRL+grave"},
		{[]string{"Ctrl", "Shift"}, "Space", "CTRL+SHIFT+space"},
		{[]string{"Alt", "Win"}, "R", "ALT+LOGO+r"},
		{[]string{"Shift", "Ctrl"}, "F9", "CTRL+SHIFT+F9"},
		{[]string{"Ctrl"}, "7", "CTRL+7"},
	} {
		mods, err := ParseModifiers(c.mods)
		if err != nil {
			t.Fatal(err)
		}
		key, err := ParseKey(c.key)
		if err != nil {
			t.Fatal(err)
		}
		if got := portalTrigger(mods, key); got != c.want {
			t.Errorf("%v+%s: got %q, want %q", c.mods, c.key, got, c.want)
		}
	}
}

// Every key the settings offer must have a portal name.
func TestEveryAllowedKeyParses(t *testing.T) {
	for _, k := range AllowedKeys {
		if _, err := ParseKey(k); err != nil {
			t.Errorf("%s: %v", k, err)
		}
	}
}

// The desktop's list arrives bare in a signal and wrapped in a Variant in
// a results dictionary; both must read the same.
func TestPortalTriggers(t *testing.T) {
	rows := [][]any{
		{"dictation", map[string]dbus.Variant{"trigger_description": dbus.MakeVariant("Ctrl+`")}},
		{"cleanup", map[string]dbus.Variant{"description": dbus.MakeVariant("Clean up")}},
	}
	for name, v := range map[string]any{"bare": rows, "variant": dbus.MakeVariant(rows)} {
		got := portalTriggers(v)
		if got["dictation"] != "Ctrl+`" || got["cleanup"] != "" || len(got) != 2 {
			t.Errorf("%s: got %v", name, got)
		}
	}
}
