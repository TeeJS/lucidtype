//go:build linux

// paths_linux.go: where LucidType keeps its files on Linux, following the
// XDG base-directory rules every desktop uses:
//
//	settings  $XDG_CONFIG_HOME/lucidtype   (default ~/.config/lucidtype)
//	logs      $XDG_STATE_HOME/lucidtype    (default ~/.local/state/lucidtype)
package main

import (
	"os"
	"path/filepath"
)

// xdgDir returns $<env>/lucidtype, or ~/<fallback...>/lucidtype when the
// variable isn't set (the usual case).
func xdgDir(env string, fallback ...string) (string, error) {
	if base := os.Getenv(env); filepath.IsAbs(base) {
		return filepath.Join(base, "lucidtype"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(append(append([]string{home}, fallback...), "lucidtype")...), nil
}

// configDir is the folder config.json lives in; it's created if missing.
func configDir() (string, error) {
	dir, err := xdgDir("XDG_CONFIG_HOME", ".config")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// logDir is where debug.log goes ("" if the home folder can't be found).
func logDir() string {
	dir, err := xdgDir("XDG_STATE_HOME", ".local", "state")
	if err != nil {
		return ""
	}
	return dir
}

// dataDir holds LucidType's own working files (the CLIs' neutral folder).
func dataDir() string {
	dir, err := configDir()
	if err != nil {
		return ""
	}
	return dir
}
