//go:build windows

// platform_windows.go: the Windows side of the small "seams" the portable UI
// code (ui_*.go) calls. The UI files never touch Win32 themselves; anything
// that needs an OS call goes through one of these functions instead, so a Mac
// build only has to supply a platform_darwin.go with the same functions.
//
// The seams (every one must exist on each platform):
//
//	raiseWindow(w)          pop a Fyne window in front of the app the user is in
//	beep(freqHz, ms)        a short tone (recording start/stop, failure signal)
//	showTrayNotice(...)     a notification on LucidType's tray icon (notify_windows.go)
//	setProcessDPIAware()    opt into sharp (non-blurry) windows on HiDPI screens
//
// Each one is best-effort: if it fails we log and carry on, because none of
// them is allowed to break dictation, cleanup or rewrite.
package main

import (
	"log"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver"
	"golang.org/x/sys/windows"
)

var (
	// procBeep is kernel32!Beep. On modern Windows it plays through the
	// default audio device (no PC speaker needed).
	procBeep = kernel32.NewProc("Beep")

	// SetProcessDpiAwarenessContext is Windows 10 1703+. Looked up lazily so
	// an older Windows simply skips it (Find() reports the missing export).
	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
)

// raiseWindow brings a Fyne window to the front, over the app the user was in.
//
// Why Fyne can't do this alone: right after a global hotkey the app the user
// is typing in is still the foreground app, so LucidType is a *background*
// process, and Windows refuses to let a background process steal the
// foreground ("foreground lock"). Fyne's own Show/RequestFocus hit that wall
// and the window opens BEHIND the source app. So we get the window's real
// Win32 handle (HWND) from Fyne's driver and use our proven two-step from
// paster.go:
//   - bringToFront: a topmost→not-topmost toggle changes the z-order (drawn on
//     top), which needs no foreground rights;
//   - forceForeground: the AttachThreadInput dance that gives it keyboard focus.
//
// Must run on the Fyne thread (inside fyne.Do, or a Fyne callback), because
// RunNative hands us the handle on the thread that owns the window.
func raiseWindow(w fyne.Window) {
	nw, ok := w.(driver.NativeWindow)
	if !ok {
		log.Print("raiseWindow: window has no native handle")
		return
	}
	nw.RunNative(func(ctx any) {
		wc, ok := ctx.(driver.WindowsWindowContext)
		if !ok {
			log.Printf("raiseWindow: unexpected native context %T", ctx)
			return
		}
		bringToFront(wc.HWND)
		forceForeground(wc.HWND)
	})
}

// beep is a thin wrapper over kernel32!Beep. The call blocks for durationMs,
// which is fine for the 90–120 ms chimes we use (the user is waiting on the
// hotkey anyway).
func beep(freqHz, durationMs uint32) {
	procBeep.Call(uintptr(freqHz), uintptr(durationMs))
}

// setProcessDPIAware opts the process into per-monitor (v2) DPI awareness, so
// Windows doesn't bitmap-stretch our windows into blurriness on a scaled
// display. This used to come from the exe's embedded manifest (<dpiAware>);
// the manifest now comes from the C toolchain instead (see the Build section
// of CLAUDE.md for why), so we ask for it in code, first thing in main().
// GLFW (Fyne's window layer) asks for the same thing when it starts; whichever
// call comes second just fails harmlessly because it's already set.
func setProcessDPIAware() {
	if procSetProcessDpiAwarenessContext.Find() != nil {
		return // Windows older than 10 1703: GLFW falls back to older APIs
	}
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 is the pseudo-handle -4.
	perMonitorV2 := ^uintptr(3) // two's complement of 3 == -4 as a uintptr
	if r, _, err := procSetProcessDpiAwarenessContext.Call(perMonitorV2); r == 0 {
		// ERROR_ACCESS_DENIED just means "already set"; anything else is
		// worth a log line but never fatal.
		if err != windows.ERROR_ACCESS_DENIED {
			log.Printf("dpi: SetProcessDpiAwarenessContext failed: %v", err)
		}
	}
}

// platformEOL converts text from the UI (Fyne always uses a bare "\n") to the
// line ending this OS's apps expect on the clipboard. Windows apps expect
// "\r\n" — the old walk text boxes returned exactly that, and some targets
// (classic EDIT controls, some Outlook paths) show a lone "\n" as nothing.
func platformEOL(s string) string { return toCRLF(s) }

// Settings wording that names Windows features (platform_darwin.go has the
// Mac wording).
const (
	trayMenuWhere     = "right-click the LucidType tray icon"
	micDefaultHint    = "(\"System Default\" follows your Windows default mic. Applies on your next dictation.)"
	micLevelHint      = "(System-wide: changes the Windows mic level for every app, not just LucidType.)"
	copilotInstallCmd = "winget install GitHub.Copilot"
)

// The review window's Apply shortcut: Ctrl+Enter.
var applyModifiers = []fyne.KeyModifier{fyne.KeyModifierControl}

const applyButtonLabel = "Apply (Ctrl+Enter)"

// openURL opens a web link in the default browser through the Windows shell
// (ShellExecute "open"). Fyne's own OpenURL starts "rundll32 url.dll,..."
// as a child process, a pattern endpoint protection watches for, so links
// in our windows call this instead.
func openURL(u string) {
	verb, _ := windows.UTF16PtrFromString("open")
	target, err := windows.UTF16PtrFromString(u)
	if err != nil {
		return
	}
	if err := windows.ShellExecute(0, verb, target, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		log.Printf("open link %s: %v", u, err)
	}
}
