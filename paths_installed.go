package main

// paths_installed.go: where an INSTALLED Windows copy keeps config.json.
//
// LucidType for Windows comes two ways:
//
//   - Portable (lucidtype.exe by itself): config.json sits next to the exe,
//     so the folder can be copied anywhere with its settings.
//   - Installed (lucidtype-setup.exe): the exe lives in Program Files, which
//     an ordinary user can't write to. config.json therefore goes to the
//     user's own profile, %APPDATA%\LucidType. Only data goes there, never
//     the program.
//
// How the exe knows which one it is: the installer drops a small marker file
// (installedMarker) next to the exe. No marker means portable. That is
// simpler and safer than guessing from the folder name or testing whether
// the folder is writable (a portable copy on a read-only share would be
// misread as installed).
//
// This file has no build tag so its test runs on every system's CI; only
// paths_windows.go calls it.

import "path/filepath"

// installedMarker is the file the Windows installer writes next to
// lucidtype.exe (packaging/windows/lucidtype.iss). Its content doesn't matter.
const installedMarker = "installed.marker"

// installedConfigFolder is LucidType's folder under %APPDATA%.
const installedConfigFolder = "LucidType"

// windowsConfigDir picks the folder for config.json on Windows.
//
//	exeDir   the folder lucidtype.exe is in
//	appData  the value of %APPDATA% ("" if it isn't set)
//	exists   reports whether a file exists (os.Stat in real use; a fake in tests)
//
// An installed copy with no %APPDATA% falls back to the exe's folder: saving
// will fail there, and LucidType already tells the user when it can't save.
func windowsConfigDir(exeDir, appData string, exists func(path string) bool) string {
	if appData != "" && exists(filepath.Join(exeDir, installedMarker)) {
		return filepath.Join(appData, installedConfigFolder)
	}
	return exeDir
}
