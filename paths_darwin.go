//go:build darwin

// paths_darwin.go: where LucidType keeps its files on a Mac. Not next to the
// program, as on Windows: the program lives inside LucidType.app, which is
// code-signed (writing into it breaks the signature) and, in /Applications,
// not writable by a normal user. So we use the standard per-user folders:
//
//	config.json, test.wav, CLI working folder   ~/Library/Application Support/LucidType
//	debug.log                                   ~/Library/Logs/LucidType
//
// (Console.app lists ~/Library/Logs, so the log is easy to find there.)
package main

import (
	"os"
	"path/filepath"
)

// configDir is ~/Library/Application Support/LucidType, created if needed.
func configDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, "Library", "Application Support", "LucidType")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// logDir is ~/Library/Logs/LucidType, or "" if the home folder is unknown.
func logDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Logs", "LucidType")
}

// dataDir is the config folder (created if needed), or "" on failure.
func dataDir() string {
	dir, err := configDir()
	if err != nil {
		return ""
	}
	return dir
}
