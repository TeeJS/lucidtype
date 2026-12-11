//go:build windows

// paths_windows.go: where LucidType keeps its files on Windows.
//
//	config.json   portable copy: next to lucidtype.exe (copy the folder, keep settings)
//	              installed copy: %APPDATA%\LucidType (see paths_installed.go)
//	debug.log     %LOCALAPPDATA%\lucidtype
//	test.wav, CLI working folder   %LOCALAPPDATA%\lucidtype
package main

import (
	"os"
	"path/filepath"
)

// configDir is the folder holding config.json: the .exe's own folder for the
// portable copy, %APPDATA%\LucidType for a copy the installer put in Program
// Files (windowsConfigDir decides). The %APPDATA% folder is created if it's
// missing, since nothing else makes it.
func configDir() (string, error) {
	exePath, err := os.Executable()
	if err != nil {
		return "", err
	}
	exeDir := filepath.Dir(exePath)
	dir := windowsConfigDir(exeDir, os.Getenv("APPDATA"), fileExists)
	if dir != exeDir {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// fileExists reports whether path is there (a file or a folder).
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// logDir is %LOCALAPPDATA%\lucidtype, or "" if LOCALAPPDATA isn't set.
func logDir() string {
	appData := os.Getenv("LOCALAPPDATA")
	if appData == "" {
		return ""
	}
	return filepath.Join(appData, "lucidtype")
}

// dataDir is the same folder as the log on Windows.
func dataDir() string { return logDir() }
