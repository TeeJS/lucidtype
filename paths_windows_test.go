//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// locationFixture gives a test its own exe folder and %APPDATA%.
func locationFixture(t *testing.T) (exeDir, profile string) {
	t.Helper()
	exeDir = filepath.Join(t.TempDir(), "portable")
	appData := filepath.Join(t.TempDir(), "Roaming")
	for _, d := range []string{exeDir, appData} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("APPDATA", appData)
	exeFolderForTest = exeDir
	t.Cleanup(func() { exeFolderForTest = "" })
	return exeDir, filepath.Join(appData, installedConfigFolder)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSettingsLocationFreshDownload(t *testing.T) {
	_, profile := locationFixture(t)
	if settingsLocationPending() {
		t.Fatal("a fresh download must not be asked")
	}
	if dir, err := configDir(); err != nil || dir != profile {
		t.Fatalf("configDir = %q, %v; want the profile %q", dir, err, profile)
	}
	if !settingsLocationChoosable() || settingsLocation() != settingsInProfile {
		t.Fatal("fresh download: want choosable, in the profile")
	}
}

func TestSettingsLocationOldPortableAsksThenProfile(t *testing.T) {
	exeDir, profile := locationFixture(t)
	writeFile(t, filepath.Join(exeDir, configFilename), `{"old":"portable"}`)
	if !settingsLocationPending() {
		t.Fatal("an old portable copy must be asked")
	}
	if dir, _ := configDir(); dir != exeDir {
		t.Fatalf("until answered, settings stay next to the exe; got %q", dir)
	}
	// The profile already holds another copy's settings: they must be kept.
	writeFile(t, filepath.Join(profile, configFilename), `{"other":"installed"}`)
	if err := setSettingsLocation(settingsInProfile); err != nil {
		t.Fatal(err)
	}
	if settingsLocationPending() {
		t.Fatal("answered: must not ask again")
	}
	if dir, _ := configDir(); dir != profile {
		t.Fatalf("after choosing the profile, configDir = %q", dir)
	}
	kept, _ := filepath.Glob(filepath.Join(profile, configFilename+".before-*"))
	if len(kept) != 1 {
		t.Fatalf("want the earlier profile config kept under a dated name, found %v", kept)
	}
	if data, _ := os.ReadFile(kept[0]); !strings.Contains(string(data), "installed") {
		t.Fatalf("the kept copy has the wrong content: %s", data)
	}
	// The old file beside the exe is left alone (an older exe still works).
	if data, _ := os.ReadFile(filepath.Join(exeDir, configFilename)); !strings.Contains(string(data), "portable") {
		t.Fatal("the config next to the exe must be left as it was")
	}
}

func TestSettingsLocationOldPortableStaysPortable(t *testing.T) {
	exeDir, profile := locationFixture(t)
	writeFile(t, filepath.Join(exeDir, configFilename), `{"old":"portable"}`)
	if err := setSettingsLocation(settingsInExeFolder); err != nil {
		t.Fatal(err)
	}
	if settingsLocationPending() || settingsLocation() != settingsInExeFolder {
		t.Fatal("want: answered, next to the exe")
	}
	if kept, _ := filepath.Glob(filepath.Join(exeDir, configFilename+".before-*")); len(kept) != 0 {
		t.Fatalf("staying put must not make a dated copy, found %v", kept)
	}
	if fileExists(profile) {
		t.Fatal("staying portable must not create the profile folder")
	}
}

func TestSettingsLocationSwitchBackAndForth(t *testing.T) {
	exeDir, profile := locationFixture(t)
	if err := setSettingsLocation(settingsInExeFolder); err != nil {
		t.Fatal(err)
	}
	if dir, _ := configDir(); dir != exeDir {
		t.Fatalf("portable chosen on a fresh copy: configDir = %q", dir)
	}
	if err := setSettingsLocation(settingsInProfile); err != nil {
		t.Fatal(err)
	}
	if dir, _ := configDir(); dir != profile {
		t.Fatalf("back to the profile: configDir = %q", dir)
	}
}

func TestSettingsLocationInstalledCopy(t *testing.T) {
	exeDir, profile := locationFixture(t)
	writeFile(t, filepath.Join(exeDir, installedMarker), "x")
	if settingsLocationChoosable() || settingsLocationPending() {
		t.Fatal("an installed copy has no choice and is never asked")
	}
	if dir, _ := configDir(); dir != profile {
		t.Fatalf("installed copy: configDir = %q, want %q", dir, profile)
	}
	if err := setSettingsLocation(settingsInExeFolder); err == nil {
		t.Fatal("an installed copy must refuse the portable choice")
	}
}
