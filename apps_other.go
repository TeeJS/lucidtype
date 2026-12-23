//go:build !windows

package main

// Only Windows can say which app the text is going into so far (Wayland
// doesn't tell an app what has the focus).
const canReadWindowTitle = false

func appTitle(sourceApp) string { return "" }
