//go:build !windows

// warmmic_other.go: the warm mic (warmmic.go) is Windows only for now. On a
// Mac and on Linux the microphone opens when you press the key, as before.

package main

const warmMicSupported = false

func sessionLocked() bool { return false }

func captureFingerprint() string { return "" }
