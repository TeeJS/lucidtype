package main

// terminals.go: which windows are terminals. On Linux a terminal pastes
// with Ctrl+Shift+V (Ctrl+V means something else there), so LucidType asks
// the desktop which window is in front and picks the key by this list.
// Only terminals that paste with Ctrl+Shift+V belong here.

import "strings"

// terminalWindowClasses are window classes (app ids), lower case.
var terminalWindowClasses = map[string]bool{
	"org.kde.konsole":          true,
	"konsole":                  true,
	"org.kde.yakuake":          true,
	"yakuake":                  true,
	"kitty":                    true,
	"alacritty":                true,
	"foot":                     true,
	"footclient":               true,
	"org.gnome.terminal":       true,
	"gnome-terminal":           true,
	"gnome-terminal-server":    true,
	"org.gnome.ptyxis":         true,
	"org.gnome.console":        true,
	"kgx":                      true,
	"org.wezfurlong.wezterm":   true,
	"wezterm":                  true,
	"com.mitchellh.ghostty":    true,
	"ghostty":                  true,
	"com.gexperts.tilix":       true,
	"tilix":                    true,
	"xfce4-terminal":           true,
	"terminator":               true,
	"io.elementary.terminal":   true,
	"com.raggesilver.blackbox": true,
	"qterminal":                true,
	"lxterminal":               true,
	"mate-terminal":            true,
	"deepin-terminal":          true,
}

// isTerminalClass reports whether a window class names a terminal.
func isTerminalClass(class string) bool {
	return terminalWindowClasses[strings.ToLower(strings.TrimSpace(class))]
}
