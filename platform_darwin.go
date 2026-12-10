//go:build darwin

// platform_darwin.go: the macOS side of the seams the portable UI code
// calls (platform_windows.go lists them and explains each one).
package main

import (
	"log"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver"

	"github.com/TeeJS/lucidtype/internal/mac/appkit"
)

// raiseWindow brings a Fyne window in front of the app the user is in, with
// keyboard focus. Same problem as on Windows: after a global hotkey,
// LucidType is a background app. On the Mac we activate our own app and then
// order the window front (appkit.RaiseWindow). Must run on the Fyne thread,
// which on macOS is the main thread, where AppKit calls belong.
func raiseWindow(w fyne.Window) {
	nw, ok := w.(driver.NativeWindow)
	if !ok {
		log.Print("raiseWindow: window has no native handle")
		return
	}
	nw.RunNative(func(ctx any) {
		mc, ok := ctx.(driver.MacWindowContext)
		if !ok {
			log.Printf("raiseWindow: unexpected native context %T", ctx)
			return
		}
		appkit.RaiseWindow(mc.NSWindow)
	})
}

// beep plays the user's system alert sound. macOS has no "tone at this
// frequency" call like Windows' Beep, and the alert sound respects the
// user's own sound settings (Claude's call). The frequency is ignored; we
// still wait out the duration so sequences like the double failure beep
// keep the same rhythm as on Windows.
func beep(_, durationMs uint32) {
	appkit.Beep()
	time.Sleep(time.Duration(durationMs) * time.Millisecond)
}

// setProcessDPIAware: nothing to do. macOS renders every app at the screen's
// scale (Retina) by itself; Info.plist sets NSHighResolutionCapable.
func setProcessDPIAware() {}

// platformEOL: Mac apps use a bare "\n", exactly what Fyne gives us.
func platformEOL(s string) string { return s }

// Settings wording that names Mac features (platform_windows.go has the
// Windows wording).
const (
	trayMenuWhere     = "click the LucidType icon in the menu bar"
	micDefaultHint    = "(\"System Default\" follows the input picked in System Settings → Sound. Applies on your next dictation.)"
	micLevelHint      = "(System-wide: this is the Input level in System Settings → Sound, for every app, not just LucidType.)"
	copilotInstallCmd = "npm install -g @github/copilot"
)

// The review window's Apply shortcut: Ctrl+Enter as on Windows, plus the
// Mac's usual Cmd+Enter.
var applyModifiers = []fyne.KeyModifier{fyne.KeyModifierControl, fyne.KeyModifierSuper}

const applyButtonLabel = "Apply (⌘Enter)"

// openURL opens a web link in the default browser (NSWorkspace, in-process;
// platform_windows.go uses ShellExecute for the same reason: no spawned
// helper process).
func openURL(u string) { appkit.OpenURL(u) }
