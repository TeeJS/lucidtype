//go:build !linux

package main

// Watching the front window is a Linux (KDE) matter: activewindow_linux.go.
func stopWatchingActiveWindow() {}
