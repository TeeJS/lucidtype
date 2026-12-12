//go:build !windows

package main

// The choice of where settings are kept exists only on Windows
// (paths_windows.go). The Mac and Linux have one fixed place.

func settingsLocationChoosable() bool  { return false }
func settingsLocationPending() bool    { return false }
func settingsLocation() string         { return settingsInProfile }
func setSettingsLocation(string) error { return nil }
