//go:build darwin

// pill_darwin.go: the Mac half of the helper pill (pill.go).
// PLACEHOLDER so the Mac build compiles: the Mac agent replaces these with
// the proven recipe (non-activating subclass + _setPreventsActivation,
// floating level, all Spaces; bottom-centre placement on the active screen).
package main

import (
	"fyne.io/fyne/v2"

	machotkey "github.com/TeeJS/lucidtype/internal/mac/hotkey"
)

// pillEscKey is Esc (macOS virtual key 0x35), claimed only while recording.
const pillEscKey = machotkey.Key(0x35)

// makePillNonActivating: TODO (Mac agent).
func makePillNonActivating(w fyne.Window) {}

// placePill: TODO (Mac agent).
func placePill(w fyne.Window, size fyne.Size) {}
