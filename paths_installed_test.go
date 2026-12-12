package main

import (
	"path/filepath"
	"testing"
)

func TestWindowsConfigDir(t *testing.T) {
	exeDir := filepath.Join("D:", "Tools", "LucidType")
	appData := filepath.Join("C:", "Users", "me", "AppData", "Roaming")
	profile := filepath.Join(appData, installedConfigFolder)
	marker := filepath.Join(exeDir, installedMarker)
	exeConfig := filepath.Join(exeDir, configFilename)

	has := func(paths ...string) func(string) bool {
		return func(p string) bool {
			for _, x := range paths {
				if p == x {
					return true
				}
			}
			return false
		}
	}

	cases := []struct {
		name    string
		appData string
		choice  string
		exists  func(string) bool
		wantDir string
		wantAsk bool
	}{
		{"installed: always the profile", appData, "", has(marker), profile, false},
		{"installed: a stray 'exe' choice is ignored", appData, settingsInExeFolder, has(marker, exeConfig), profile, false},
		{"installed without APPDATA: the exe's folder", "", "", has(marker), exeDir, false},
		{"chose portable", appData, settingsInExeFolder, has(exeConfig), exeDir, false},
		{"chose portable, nothing saved yet", appData, settingsInExeFolder, has(), exeDir, false},
		{"chose profile, old file still beside the exe", appData, settingsInProfile, has(exeConfig), profile, false},
		{"old portable copy, no choice yet: stay and ask", appData, "", has(exeConfig), exeDir, true},
		{"fresh download: profile, no question", appData, "", has(), profile, false},
		{"marker in another folder doesn't count", appData, "", has(filepath.Join("E:", "x", installedMarker)), profile, false},
		{"no APPDATA: the exe's folder, no question", "", "", has(exeConfig), exeDir, false},
	}
	for _, c := range cases {
		dir, ask := windowsConfigDir(exeDir, c.appData, c.choice, c.exists)
		if dir != c.wantDir || ask != c.wantAsk {
			t.Errorf("%s: got (%q, ask=%v), want (%q, ask=%v)", c.name, dir, ask, c.wantDir, c.wantAsk)
		}
	}
}

func TestParseSettingsLocation(t *testing.T) {
	for in, want := range map[string]string{
		"exe":          settingsInExeFolder,
		" Profile\r\n": settingsInProfile,
		"":             "",
		"somewhere":    "",
	} {
		if got := parseSettingsLocation(in); got != want {
			t.Errorf("parseSettingsLocation(%q) = %q, want %q", in, got, want)
		}
	}
}
