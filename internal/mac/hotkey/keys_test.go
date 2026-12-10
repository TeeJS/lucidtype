//go:build darwin

package hotkey

import (
	"fmt"
	"testing"
	"time"
)

// Every key name the Windows settings GUI offers (hotkeymap.go's
// AllowedKeys) must also resolve on the Mac, so one config.json works on both.
func TestLookupKeyCoversWindowsNames(t *testing.T) {
	names := []string{"Backtick", "`", "Space"}
	for c := 'A'; c <= 'Z'; c++ {
		names = append(names, string(c))
	}
	for i := 0; i < 10; i++ {
		names = append(names, fmt.Sprint(i))
	}
	for i := 1; i <= 12; i++ {
		names = append(names, fmt.Sprintf("F%d", i))
	}
	for _, n := range names {
		if _, ok := LookupKey(n); !ok {
			t.Errorf("LookupKey(%q) not found", n)
		}
	}
}

// Spot-check codes against Apple's kVK_* values (HIToolbox/Events.h), and
// that lookup is case- and space-insensitive.
func TestLookupKeyCodes(t *testing.T) {
	cases := map[string]Key{
		"a": 0x00, "S": 0x01, "c": 0x08, "v": 0x09, "q": 0x0C, "m": 0x2E,
		"0": 0x1D, "1": 0x12, "5": 0x17, "9": 0x19,
		" backtick ": 0x32, "SPACE": 0x31,
		"f1": 0x7A, "F5": 0x60, "f12": 0x6F,
	}
	for name, want := range cases {
		got, ok := LookupKey(name)
		if !ok || got != want {
			t.Errorf("LookupKey(%q) = %#x, %v; want %#x", name, got, ok, want)
		}
	}
	if _, ok := LookupKey("VK_OEM_3"); ok {
		t.Error("unknown name should not resolve")
	}
}

// No two names may share a code unless they're deliberate aliases.
func TestKeyCodesUnique(t *testing.T) {
	aliases := map[string]bool{"`": true} // same as "backtick"
	seen := map[Key]string{}
	for n, k := range keyNames {
		if aliases[n] {
			continue
		}
		if prev, dup := seen[k]; dup {
			t.Errorf("%q and %q both map to %#x", prev, n, k)
		}
		seen[k] = n
	}
}

func TestCarbonMask(t *testing.T) {
	if got := carbonMask([]Modifier{ModCtrl, ModShift}); got != 0x1200 {
		t.Errorf("Ctrl+Shift = %#x, want 0x1200", got)
	}
	if got := carbonMask([]Modifier{ModAlt, ModWin}); got != 0x0900 {
		t.Errorf("Alt(Option)+Win(Cmd) = %#x, want 0x0900", got)
	}
	if got := carbonMask([]Modifier{ModCmd, ModCmd}); got != 0x0100 {
		t.Errorf("duplicate Cmd = %#x, want 0x0100", got)
	}
	if got := carbonMask(nil); got != 0 {
		t.Errorf("no modifiers = %#x, want 0", got)
	}
}

func TestString(t *testing.T) {
	cases := []struct {
		hk   *Hotkey
		want string
	}{
		{New([]Modifier{ModCtrl, ModShift}, KeyGrave), "Ctrl+Shift+`"},
		{New([]Modifier{ModCmd, ModOption}, KeySpace), "Cmd+Option+Space"},
		{New([]Modifier{ModAlt}, KeyF5), "Option+F5"},
		{New(nil, KeyA), "A"},
	}
	for _, c := range cases {
		if got := c.hk.String(); got != c.want {
			t.Errorf("String() = %q, want %q", got, c.want)
		}
	}
}

// The queue must never block the sender (that's the main thread in real
// use), and must deliver events in order, even with nobody reading for a while.
func TestEventQueueNeverBlocksSender(t *testing.T) {
	in, out := newEventChan()
	done := make(chan struct{})
	go func() {
		for i := 0; i < 1000; i++ {
			in <- Event{}
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("sender blocked with no reader")
	}
	for i := 0; i < 1000; i++ {
		select {
		case <-out:
		case <-time.After(2 * time.Second):
			t.Fatalf("only %d of 1000 events delivered", i)
		}
	}
	close(in)
	if _, ok := <-out; ok {
		t.Error("out should close after in closes and the queue drains")
	}
}
