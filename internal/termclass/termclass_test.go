package termclass

import "testing"

func TestIs(t *testing.T) {
	for class, want := range map[string]bool{
		"org.kde.konsole":  true,
		"Alacritty":        true,
		" kitty ":          true,
		"org.kde.kate":     false,
		"firefox_firefox":  false,
		"":                 false,
		"org.kde.konsole2": false,
	} {
		if got := Is(class); got != want {
			t.Errorf("Is(%q) = %v, want %v", class, got, want)
		}
	}
}
