//go:build linux

package main

import "testing"

// setup_linux.go: the setup window's Linux steps. Speech and the microphone
// are the same steps as on Windows; the permission step is where Linux
// differs (typing into other apps needs access to /dev/uinput).

func setupSpeechStep(cfg Config) setupStep { return newServerSetupStep(cfg) }

func setupMicSteps(cfg Config) []setupStep { return []setupStep{newMicSetupStep(cfg)} }

// setupPermissionSteps: a "Typing into other apps" step, only when Linux
// hasn't given LucidType its virtual keyboard (normally the .deb has, and
// the step isn't shown at all).
func setupPermissionSteps(cfg Config) []setupStep {
	if testing.Testing() || typingReady() {
		return nil
	}
	return []setupStep{{
		title: "Typing into other apps",
		body:  newTypingAccessGroup(),
	}}
}
