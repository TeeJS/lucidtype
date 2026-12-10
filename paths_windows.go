//go:build windows

// paths_windows.go: where LucidType keeps its files on Windows.
//
//	config.json   next to lucidtype.exe (portable: copy the folder, keep settings)
//	debug.log     %LOCALAPPDATA%\lucidtype
//	test.wav, CLI working folder   %LOCALAPPDATA%\lucidtype
package main

import (
	"os"
	"path/filepath"
)

// configDir is the folder holding config.json: the .exe's own folder.
func configDir() (string, error) {
	exePath, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Dir(exePath), nil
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
