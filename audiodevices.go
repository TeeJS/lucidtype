// audiodevices.go: the microphone types and name matching shared by every
// OS. The device list, lookup and input-level code is per OS:
// audiodevices_windows.go (WASAPI) and audiodevices_darwin.go (CoreAudio).

package main

import "strings"

// captureDevice is one selectable microphone: its stable Windows ID (what we
// persist in config) and a human-friendly name (what we show in the dropdown).
type captureDevice struct {
	ID   string
	Name string
}

// micChoice describes the mic a recording actually opened.
type micChoice struct {
	Name      string // friendly name of the device opened
	MatchedBy string // "id", "name" or "default"
	Wanted    string // the saved mic's name ("" when following the default)
	Missing   bool   // a specific mic was saved but couldn't be found
}

// normalizeMicName strips the prefixes Windows adds to a device's name when
// it is the default ("Default - ", "Communications - ") and a trailing
// "(vid:pid)" style suffix, so the same mic matches however it's labelled.
func normalizeMicName(name string) string {
	n := strings.TrimSpace(name)
	for _, p := range []string{"Default - ", "Communications - "} {
		n = strings.TrimPrefix(n, p)
	}
	if i := strings.LastIndex(n, " ("); i > 0 && strings.HasSuffix(n, ")") &&
		strings.Contains(n[i:], ":") {
		n = n[:i]
	}
	return strings.ToLower(strings.TrimSpace(n))
}
