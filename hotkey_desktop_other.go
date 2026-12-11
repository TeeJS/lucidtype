//go:build !linux

package main

// On Windows and the Mac, LucidType owns its hotkeys: a hotkey is just a
// key combination it registers itself. (On Linux the desktop owns them;
// hotkey_linux.go has the real versions of these.)

const (
	hotkeysOwnedByDesktop = false
	desktopName           = ""
	desktopNoKeyText      = ""
)

func namePlatformHotkey(*platformHotkey, string) {}
func hotkeyUnbound(*platformHotkey) string       { return "" }
func desktopHotkeyKey(string) string             { return "" }
func openDesktopHotkeySettings()                 {}
