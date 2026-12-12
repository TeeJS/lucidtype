package main

// paths_installed.go: which folder a Windows copy keeps config.json in.
//
// There are two places:
//
//   - the user's profile, %APPDATA%\LucidType ("profile"): shared by every
//     copy on the PC, survives replacing the exe;
//   - the exe's own folder ("exe"): truly portable, settings travel with it.
//
// The rule, in order (windowsConfigDir):
//
//  1. installed.marker next to the exe (the installer wrote it): profile.
//     Program Files can't be written to, so there is no choice.
//  2. settings-location.txt next to the exe says "exe" or "profile": that.
//     The choice lives in its own small file because the place settings are
//     kept can't be stored only inside the settings.
//  3. config.json next to the exe and no choice yet (a portable copy from
//     before 0.4.1): stay next to the exe for now, and ASK the user once.
//  4. nothing next to the exe (a fresh download): profile. The first-run
//     setup offers the portable choice.
//
// This file has no build tag so its test runs on every system's CI; only
// paths_windows.go calls it.

import (
	"path/filepath"
	"strings"
)

// installedMarker is the file the Windows installer writes next to
// lucidtype.exe (packaging/windows/lucidtype.nsi). Its content doesn't matter.
const installedMarker = "installed.marker"

// installedConfigFolder is LucidType's folder under %APPDATA%.
const installedConfigFolder = "LucidType"

// settingsLocationFile holds the user's choice, next to the exe: one word,
// settingsInExeFolder or settingsInProfile.
const settingsLocationFile = "settings-location.txt"

const (
	settingsInProfile   = "profile"
	settingsInExeFolder = "exe"
)

// parseSettingsLocation reads settings-location.txt's content. Anything but
// the two known words counts as "no choice made".
func parseSettingsLocation(content string) string {
	switch s := strings.ToLower(strings.TrimSpace(content)); s {
	case settingsInProfile, settingsInExeFolder:
		return s
	}
	return ""
}

// windowsConfigDir picks the folder for config.json on Windows.
//
//	exeDir   the folder lucidtype.exe is in
//	appData  the value of %APPDATA% ("" if it isn't set)
//	choice   parseSettingsLocation of settings-location.txt ("" if none)
//	exists   reports whether a file exists (os.Stat in real use; a fake in tests)
//
// ask is true only for rule 3: the caller should put the question to the user.
// With no %APPDATA% everything falls back to the exe's folder: for an
// installed copy saving will fail there, and LucidType already tells the user
// when it can't save.
func windowsConfigDir(exeDir, appData, choice string, exists func(path string) bool) (dir string, ask bool) {
	if appData == "" {
		return exeDir, false
	}
	profile := filepath.Join(appData, installedConfigFolder)
	if exists(filepath.Join(exeDir, installedMarker)) {
		return profile, false
	}
	switch choice {
	case settingsInExeFolder:
		return exeDir, false
	case settingsInProfile:
		return profile, false
	}
	if exists(filepath.Join(exeDir, configFilename)) {
		return exeDir, true
	}
	return profile, false
}
