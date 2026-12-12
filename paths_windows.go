//go:build windows

// paths_windows.go: where LucidType keeps its files on Windows.
//
//	config.json   %APPDATA%\LucidType, or next to lucidtype.exe if the user
//	              chose a portable copy (the rule is in paths_installed.go)
//	debug.log     %LOCALAPPDATA%\lucidtype
//	test.wav, CLI working folder   %LOCALAPPDATA%\lucidtype
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"
)

// exeFolderForTest replaces the exe's folder in tests ("" in real use).
var exeFolderForTest string

// exeFolder is the folder lucidtype.exe is in.
func exeFolder() (string, error) {
	if exeFolderForTest != "" {
		return exeFolderForTest, nil
	}
	exePath, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Dir(exePath), nil
}

// profileConfigDir is %APPDATA%\LucidType, or "" if APPDATA isn't set.
func profileConfigDir() string {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		return ""
	}
	return filepath.Join(appData, installedConfigFolder)
}

// resolveConfigDir applies the rule in paths_installed.go to this copy.
// ask is true when the user still has to be asked where settings go.
func resolveConfigDir() (dir string, ask bool, err error) {
	exeDir, err := exeFolder()
	if err != nil {
		return "", false, err
	}
	choice := ""
	if data, rerr := os.ReadFile(filepath.Join(exeDir, settingsLocationFile)); rerr == nil {
		choice = parseSettingsLocation(string(data))
	}
	dir, ask = windowsConfigDir(exeDir, os.Getenv("APPDATA"), choice, fileExists)
	if ask && !folderWritable(exeDir) {
		// An old portable copy in a folder that can't be written to (it
		// could never save there): use the profile, without asking, and
		// bring its settings along if the profile has none.
		dir, ask = profileConfigDir(), false
		if err := os.MkdirAll(dir, 0o700); err == nil && !fileExists(filepath.Join(dir, configFilename)) {
			if cerr := copyFile(filepath.Join(exeDir, configFilename), filepath.Join(dir, configFilename)); cerr != nil {
				log.Printf("settings: couldn't copy config.json to %s: %v", dir, cerr)
			}
		}
	}
	return dir, ask, nil
}

// configDir is the folder holding config.json. The profile folder is created
// if it's missing, since nothing else makes it.
func configDir() (string, error) {
	dir, _, err := resolveConfigDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// settingsLocationChoosable reports whether this copy lets the user pick
// where settings are kept: not an installed copy, and %APPDATA% exists.
func settingsLocationChoosable() bool {
	exeDir, err := exeFolder()
	if err != nil || profileConfigDir() == "" {
		return false
	}
	return !fileExists(filepath.Join(exeDir, installedMarker))
}

// settingsLocationPending reports whether the user still has to be asked
// (an older portable copy on its first 0.4.1 run).
func settingsLocationPending() bool {
	_, ask, err := resolveConfigDir()
	return err == nil && ask
}

// settingsLocation is where settings are kept now: settingsInExeFolder or
// settingsInProfile.
func settingsLocation() string {
	dir, _, err := resolveConfigDir()
	exeDir, err2 := exeFolder()
	if err == nil && err2 == nil && dir == exeDir {
		return settingsInExeFolder
	}
	return settingsInProfile
}

// setSettingsLocation records the user's choice next to the exe. It moves no
// settings: the caller saves the running config afterwards, which writes it
// to the new place. A config.json already in the new place that isn't this
// copy's is kept under a dated name first, so nothing is lost.
func setSettingsLocation(loc string) error {
	if loc != settingsInExeFolder && loc != settingsInProfile {
		return fmt.Errorf("unknown settings location %q", loc)
	}
	if !settingsLocationChoosable() {
		return fmt.Errorf("this copy of LucidType always keeps its settings in your user profile")
	}
	exeDir, err := exeFolder()
	if err != nil {
		return err
	}
	if loc == settingsInExeFolder && !folderWritable(exeDir) {
		return fmt.Errorf("LucidType can't save files in its own folder (%s). Move lucidtype.exe to a folder you can write to, such as Documents, or keep the settings in your user profile", exeDir)
	}
	wasPending := settingsLocationPending()
	old := settingsLocation()
	target := exeDir
	if loc == settingsInProfile {
		target = profileConfigDir()
		if err := os.MkdirAll(target, 0o700); err != nil {
			return err
		}
	}
	if loc != old || wasPending {
		// Keep whatever is already in the place we're about to save over.
		if existing := filepath.Join(target, configFilename); loc != old && fileExists(existing) {
			kept := existing + ".before-" + time.Now().Format("20060102-150405")
			if err := copyFile(existing, kept); err != nil {
				return fmt.Errorf("couldn't keep a copy of %s: %w", existing, err)
			}
			log.Printf("settings: kept the earlier %s as %s", existing, kept)
		}
	}
	if err := os.WriteFile(filepath.Join(exeDir, settingsLocationFile), []byte(loc+"\r\n"), 0o644); err != nil {
		if loc == settingsInProfile && !fileExists(filepath.Join(exeDir, configFilename)) {
			// Nothing beside the exe, so the profile is used anyway.
			return nil
		}
		return fmt.Errorf("couldn't save the choice next to lucidtype.exe: %w", err)
	}
	log.Printf("settings: now kept in %s", target)
	return nil
}

// folderWritable reports whether a file can be created in dir.
func folderWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".lucidtype-write-test-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return true
}

// copyFile copies src to dst (overwriting dst).
func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o600)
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
