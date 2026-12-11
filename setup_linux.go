//go:build linux

package main

// setup_linux.go: the setup window's Linux steps. Speech and the microphone
// are the same steps as on Windows; the permission step is where Linux
// differs (typing into other apps needs access to /dev/uinput).

func setupSpeechStep(cfg Config) setupStep { return newServerSetupStep(cfg) }

func setupMicSteps(cfg Config) []setupStep { return []setupStep{newMicSetupStep(cfg)} }

func setupPermissionSteps(cfg Config) []setupStep { return nil }
