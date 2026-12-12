package main

import "testing"

func TestIsTerminalClass(t *testing.T) {
	for class, want := range map[string]bool{
		"org.kde.konsole":  true,
		"Alacritty":        true,
		" kitty ":          true,
		"org.kde.kate":     false,
		"firefox_firefox":  false,
		"":                 false,
		"org.kde.konsole2": false,
	} {
		if got := isTerminalClass(class); got != want {
			t.Errorf("isTerminalClass(%q) = %v, want %v", class, got, want)
		}
	}
}
