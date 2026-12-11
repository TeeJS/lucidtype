package main

import (
	"path/filepath"
	"testing"
)

func TestWindowsConfigDir(t *testing.T) {
	exeDir := filepath.Join("C:", "Program Files", "LucidType")
	appData := filepath.Join("C:", "Users", "me", "AppData", "Roaming")
	marker := filepath.Join(exeDir, installedMarker)

	withMarker := func(p string) bool { return p == marker }
	noMarker := func(string) bool { return false }

	// Portable: no marker, so settings stay next to the exe.
	if got := windowsConfigDir(exeDir, appData, noMarker); got != exeDir {
		t.Fatalf("portable copy: got %q, want the exe's folder %q", got, exeDir)
	}
	// Installed: the marker sends settings to %APPDATA%\LucidType.
	want := filepath.Join(appData, installedConfigFolder)
	if got := windowsConfigDir(exeDir, appData, withMarker); got != want {
		t.Fatalf("installed copy: got %q, want %q", got, want)
	}
	// Installed but %APPDATA% isn't set: fall back to the exe's folder.
	if got := windowsConfigDir(exeDir, "", withMarker); got != exeDir {
		t.Fatalf("installed copy without APPDATA: got %q, want %q", got, exeDir)
	}
	// Only a marker next to THIS exe counts.
	other := func(p string) bool { return p == filepath.Join("D:", "elsewhere", installedMarker) }
	if got := windowsConfigDir(exeDir, appData, other); got != exeDir {
		t.Fatalf("marker in another folder: got %q, want %q", got, exeDir)
	}
}
