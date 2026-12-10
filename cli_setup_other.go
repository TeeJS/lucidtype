//go:build !windows && !darwin

package main

// cliSetupSteps: no written steps on other platforms yet.
func cliSetupSteps(backend string) (cliSetup, bool) { return cliSetup{}, false }
