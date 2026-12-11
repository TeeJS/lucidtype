//go:build !windows && !darwin && !linux

package main

// acquireSingleInstance: the Mac guard is not written yet (Mac owns it).
func acquireSingleInstance(string) bool { return true }
func showAlreadyRunning()               {}
