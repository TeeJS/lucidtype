//go:build darwin

// pill_darwin.go: the Mac half of the helper pill (pill.go): keep it from
// ever taking focus, and place it on the screen the user is working on.
// The AppKit work (and why each piece is needed) is in internal/mac/appkit.
package main

import (
	"log"
	"time"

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

// placePill puts the pill where the user last dragged it (pillSavedPos,
// see PillPos in config.go), or else at the bottom centre of the user's
// screen, just above the Dock. Either way the bottom edge is the anchor,
// so a growing pill grows upward, and it is kept fully on screen. size is
// in Fyne units, which on macOS times the canvas scale are points (GLFW's
// window coordinates). Fyne thread only.
func placePill(w fyne.Window, size fyne.Size) {
	ns := pillNSWindow(w)
	if ns == 0 {
		return
	}
	width := float64(size.Width * w.Canvas().Scale())
	if p := pillSavedPos; p != nil {
		appkit.PlacePillAt(ns, width, p.X, p.Y)
		return
	}
	appkit.PlacePill(ns, width, 12)
}

// pillDragging is true while a grip drag is being followed (Fyne thread).
var pillDragging bool

// pillDragStart starts a drag of the pill's grip. On the Mac, Fyne never
// reports the drag itself: macOS does deliver the mouse-dragged events to
// the pill (checked with an event monitor), but a window that can't become
// key doesn't pass them on to GLFW, so Fyne's Dragged/DragEnd never fire.
// So the Mac follows the mouse itself: every ~16 ms, while the left button
// is held, move the window by how far the cursor has moved on screen since
// the press; on release, save the spot through the shared pillDragEnded.
// No focus change, no extra permission. Fyne thread only.
func pillDragStart(w fyne.Window) {
	ns := pillNSWindow(w)
	if ns == 0 {
		return
	}
	appkit.PillDragStart(ns)
	if pillDragging {
		return // already following (MouseDown and a late Dragged)
	}
	pillDragging = true
	go func() {
		t := time.NewTicker(16 * time.Millisecond)
		defer t.Stop()
		for range t.C {
			done := false
			fyne.DoAndWait(func() {
				if !pillDragging {
					done = true
					return
				}
				if appkit.LeftButtonDown() {
					appkit.PillDragMove(pillNSWindow(w)) // 0 once closed: no-op
					return
				}
				pillDragging = false
				done = true
				if pillNSWindow(w) != 0 { // still open
					pillDragEnded(w)
				}
			})
			if done {
				return
			}
		}
	}()
}

// pillDragMove is Fyne's drag hook. The ticker in pillDragStart already
// moves the window, so this only repeats that move (the same cursor-delta
// position, so it never fights it). Fyne thread only.
func pillDragMove(w fyne.Window) { appkit.PillDragMove(pillNSWindow(w)) }

// pillPositionFraction reports the pill's spot in PillPos's fractions (see
// config.go). ok is false if the screen isn't known. Fyne thread only.
func pillPositionFraction(w fyne.Window) (fx, fy float64, ok bool) {
	return appkit.PillFraction(pillNSWindow(w))
}
