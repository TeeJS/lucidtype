//go:build darwin

package hotkey

import (
	"fmt"
	"sort"
	"strings"
)

// Modifier is a Carbon modifier-key mask. Carbon describes "which modifier
// keys must be held" as bits in one number; we OR them together when we
// register (see carbonMask).
//
// The values are Carbon's own constants from <HIToolbox/Events.h>:
// cmdKey, shiftKey, optionKey, controlKey.
type Modifier uint32

const (
	ModCmd    Modifier = 0x0100 // ⌘ Command
	ModShift  Modifier = 0x0200 // ⇧ Shift
	ModOption Modifier = 0x0800 // ⌥ Option
	ModCtrl   Modifier = 0x1000 // ⌃ Control

	// Aliases so the names LucidType's config.json already uses ("Alt",
	// "Win") mean the matching Mac key. Option sits where Alt does on a PC
	// keyboard, and Command sits where the Windows key does.
	ModAlt = ModOption
	ModWin = ModCmd
)

// String is used in log lines ("Ctrl+Shift+`").
func (m Modifier) String() string {
	switch m {
	case ModCmd:
		return "Cmd"
	case ModShift:
		return "Shift"
	case ModOption:
		return "Option"
	case ModCtrl:
		return "Ctrl"
	}
	return fmt.Sprintf("Modifier(%#x)", uint32(m))
}

// carbonMask ORs a list of modifiers into the single mask Carbon wants.
// Listing the same modifier twice is harmless (OR is idempotent).
func carbonMask(mods []Modifier) uint32 {
	var mask uint32
	for _, m := range mods {
		mask |= uint32(m)
	}
	return mask
}

// Key is a macOS virtual key code: the number of a physical key POSITION
// on the keyboard (US-ANSI layout names), not the character it types.
// That's why A is 0 and S is 1: the codes follow the original Apple
// keyboard's wiring, not the alphabet. These are NOT the Windows VK codes
// the root hotkeymap.go uses, so the Mac build needs this table instead.
type Key uint16

// Letters (kVK_ANSI_*).
const (
	KeyA Key = 0x00
	KeyS Key = 0x01
	KeyD Key = 0x02
	KeyF Key = 0x03
	KeyH Key = 0x04
	KeyG Key = 0x05
	KeyZ Key = 0x06
	KeyX Key = 0x07
	KeyC Key = 0x08
	KeyV Key = 0x09
	KeyB Key = 0x0B
	KeyQ Key = 0x0C
	KeyW Key = 0x0D
	KeyE Key = 0x0E
	KeyR Key = 0x0F
	KeyY Key = 0x10
	KeyT Key = 0x11
	KeyO Key = 0x1F
	KeyU Key = 0x20
	KeyI Key = 0x22
	KeyP Key = 0x23
	KeyL Key = 0x25
	KeyJ Key = 0x26
	KeyK Key = 0x28
	KeyN Key = 0x2D
	KeyM Key = 0x2E
)

// Digits on the main row.
const (
	Key1 Key = 0x12
	Key2 Key = 0x13
	Key3 Key = 0x14
	Key4 Key = 0x15
	Key6 Key = 0x16
	Key5 Key = 0x17
	Key9 Key = 0x19
	Key7 Key = 0x1A
	Key8 Key = 0x1C
	Key0 Key = 0x1D
)

// Other keys LucidType's settings offer.
const (
	KeySpace Key = 0x31
	KeyGrave Key = 0x32 // ` ~ (LucidType calls it "Backtick")
)

// Function keys. Note: on most Mac keyboards F1–F12 are media keys
// (brightness, volume…) unless Fn is held, so a chord on an F-key may need
// Fn too. Backtick/letters are the better defaults on a Mac.
const (
	KeyF1  Key = 0x7A
	KeyF2  Key = 0x78
	KeyF3  Key = 0x63
	KeyF4  Key = 0x76
	KeyF5  Key = 0x60
	KeyF6  Key = 0x61
	KeyF7  Key = 0x62
	KeyF8  Key = 0x64
	KeyF9  Key = 0x65
	KeyF10 Key = 0x6D
	KeyF11 Key = 0x67
	KeyF12 Key = 0x6F
)

// keyNames maps the SAME friendly names hotkeymap.go uses for Windows
// (lowercased) to Mac key codes, so config.json stays identical on both.
var keyNames = map[string]Key{
	"backtick": KeyGrave, "`": KeyGrave, "space": KeySpace,

	"a": KeyA, "b": KeyB, "c": KeyC, "d": KeyD, "e": KeyE, "f": KeyF,
	"g": KeyG, "h": KeyH, "i": KeyI, "j": KeyJ, "k": KeyK, "l": KeyL,
	"m": KeyM, "n": KeyN, "o": KeyO, "p": KeyP, "q": KeyQ, "r": KeyR,
	"s": KeyS, "t": KeyT, "u": KeyU, "v": KeyV, "w": KeyW, "x": KeyX,
	"y": KeyY, "z": KeyZ,

	"0": Key0, "1": Key1, "2": Key2, "3": Key3, "4": Key4,
	"5": Key5, "6": Key6, "7": Key7, "8": Key8, "9": Key9,

	"f1": KeyF1, "f2": KeyF2, "f3": KeyF3, "f4": KeyF4, "f5": KeyF5, "f6": KeyF6,
	"f7": KeyF7, "f8": KeyF8, "f9": KeyF9, "f10": KeyF10, "f11": KeyF11, "f12": KeyF12,
}

// LookupKey turns a friendly key name ("Backtick", "A", "F5") into a Mac
// key code. Case-insensitive.
func LookupKey(name string) (Key, bool) {
	k, ok := keyNames[strings.ToLower(strings.TrimSpace(name))]
	return k, ok
}

// String gives the friendly name back for log lines ("`", "A", "F5").
func (k Key) String() string {
	switch k {
	case KeyGrave:
		return "`"
	case KeySpace:
		return "Space"
	}
	// Pick a deterministic name among the aliases (shortest, then sorted).
	var names []string
	for n, v := range keyNames {
		if v == k {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return fmt.Sprintf("Key(%#x)", uint16(k))
	}
	sort.Slice(names, func(i, j int) bool {
		if len(names[i]) != len(names[j]) {
			return len(names[i]) < len(names[j])
		}
		return names[i] < names[j]
	})
	return strings.ToUpper(names[0])
}
