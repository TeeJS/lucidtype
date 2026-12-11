//go:build linux

// platform_linux.go: small Linux-specific pieces (platform_windows.go and
// platform_darwin.go have the same list for their systems).
package main

import (
	"log"
	"time"

	"fyne.io/fyne/v2"
	"github.com/godbus/dbus/v5"
)

// linuxAppID is LucidType's desktop name: its .desktop file is
// io.github.TeeJS.LucidType.desktop, and KDE files its shortcuts and
// notifications under it.
const linuxAppID = "io.github.TeeJS.LucidType"

// raiseWindow asks the desktop to bring a window forward. Wayland decides;
// KDE usually allows it for a window the app has just opened.
func raiseWindow(w fyne.Window) { w.RequestFocus() }

// beep: LucidType has no sound of its own on Linux yet. Waiting out the
// duration keeps sequences like the double failure beep in rhythm.
func beep(_, durationMs uint32) { time.Sleep(time.Duration(durationMs) * time.Millisecond) }

// setProcessDPIAware: nothing to do; Wayland tells every app its scale.
func setProcessDPIAware() {}

// platformEOL: Linux apps use a bare "\n", exactly what Fyne gives us.
func platformEOL(s string) string { return s }

// Settings wording that names desktop features.
const (
	trayMenuWhere     = "click the LucidType icon in the system tray"
	micDefaultHint    = "(\"System Default\" follows the input picked in System Settings → Sound. Applies on your next dictation.)"
	micLevelHint      = "(LucidType can't change the microphone level on Linux yet; use System Settings → Sound.)"
	copilotInstallCmd = "npm install -g @github/copilot"
)

// The review window's Apply shortcut: Ctrl+Enter, as on Windows.
var applyModifiers = []fyne.KeyModifier{fyne.KeyModifierControl}

const applyButtonLabel = "Apply (Ctrl+Enter)"

// sessionBus is one shared connection for the small desktop calls below
// (the hotkeys keep their own; see hotkey_linux.go).
func sessionBus() (*dbus.Conn, error) { return dbus.SessionBus() }

// registerPortalAppID tells the desktop's portal which app this connection
// belongs to, so KDE lists the hotkeys under "LucidType". It only works
// when LucidType's .desktop file is installed (the .deb does that); run
// from a build folder, KDE names the entry after the terminal instead.
func registerPortalAppID(conn *dbus.Conn) {
	call := conn.Object("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop").
		Call("org.freedesktop.host.portal.Registry.Register", 0, linuxAppID, map[string]dbus.Variant{})
	if call.Err != nil {
		log.Printf("portal: couldn't register as %s (%v); the desktop will name LucidType itself", linuxAppID, call.Err)
	}
}

// linuxNotify shows a desktop notification without Fyne (used before the
// app object exists).
func linuxNotify(title, text string) {
	conn, err := sessionBus()
	if err != nil {
		log.Printf("notify: no session D-Bus: %v", err)
		return
	}
	call := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications").
		Call("org.freedesktop.Notifications.Notify", 0,
			"LucidType", uint32(0), "", title, text, []string{}, map[string]dbus.Variant{}, int32(-1))
	if call.Err != nil {
		log.Printf("notify: %v", call.Err)
	}
}

// openURL opens a web link in the default browser through the desktop's
// portal (in-process; no helper program is started).
func openURL(u string) {
	conn, err := sessionBus()
	if err != nil {
		log.Printf("openURL: no session D-Bus: %v", err)
		return
	}
	call := conn.Object("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop").
		Call("org.freedesktop.portal.OpenURI.OpenURI", 0, "", u, map[string]dbus.Variant{})
	if call.Err != nil {
		log.Printf("openURL(%s): %v", u, call.Err)
	}
}
