//go:build darwin

// pill_darwin.go: the Mac half of the helper pill (pill.go): keep it from
// ever taking focus, and place it on the screen the user is working on.
// The AppKit work (and why each piece is needed) is in internal/mac/appkit.
package main

import (
	"log"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver"

	"github.com/TeeJS/lucidtype/internal/mac/appkit"
	machotkey "github.com/TeeJS/lucidtype/internal/mac/hotkey"
)

// pillEscKey is Esc (macOS virtual key 0x35), claimed with no modifier keys
// only while the pill records, as a Carbon hotkey like our other hotkeys (no
// extra permission).
const pillEscKey = machotkey.Key(0x35)

// pillNSWindow returns the pill's NSWindow, or 0. Fyne thread only.
func pillNSWindow(w fyne.Window) uintptr {
	nw, ok := w.(driver.NativeWindow)
	if !ok {
		return 0
	}
	var ns uintptr
	nw.RunNative(func(ctx any) {
		if mc, ok := ctx.(driver.MacWindowContext); ok {
			ns = mc.NSWindow
		}
	})
	return ns
}

// makePillNonActivating: never take focus or activate LucidType, float on
// top on every Space, round the window's corners with a blue outline, and
// note the user's screen. Fyne thread, after Show
// (shared showPillWindow has already shown it with FocusOnShow off).
func makePillNonActivating(w fyne.Window) {
	ns := pillNSWindow(w)
	if ns == 0 {
		log.Print("pill: window has no native handle")
		return
	}
	// The outline colour comes from shared pillBorderColor (pill.go), the
	// same source as the Windows DWM border (T.J. #648).
	if !appkit.MakePillNonActivating(ns, pillBorderColor()) {
		log.Print("pill: macOS lacks the no-activation switch; clicking the pill may take focus")
	}
}

// placePill puts the pill at the bottom centre of the user's screen, just
// above the Dock. size is in Fyne units, which on macOS times the canvas
// scale are points (GLFW's window coordinates). Fyne thread only.
func placePill(w fyne.Window, size fyne.Size) {
	ns := pillNSWindow(w)
	if ns == 0 {
		return
	}
	appkit.PlacePill(ns, float64(size.Width*w.Canvas().Scale()), 12)
}
