//go:build windows

// setup_windows.go: the setup window's platform steps (see ui_setup.go).
// The Mac's version (setup_darwin.go) offers Apple speech in the speech step
// and adds the microphone and paste-permission steps.
package main

// setupSpeechStep: Windows uses a speech-to-text server.
func setupSpeechStep(cfg Config) setupStep { return newServerSetupStep(cfg) }

// setupMicSteps: Windows needs no permission, so the mic gets its own step.
func setupMicSteps(cfg Config) []setupStep { return []setupStep{newMicSetupStep(cfg)} }

// setupPermissionSteps: Windows needs no permissions for the mic or pasting.
func setupPermissionSteps(cfg Config) []setupStep { return nil }
