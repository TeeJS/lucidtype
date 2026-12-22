//go:build !windows

package main

// Muting while recording is Windows only so far.
const canMuteSound = false

func muteSound()   {}
func unmuteSound() {}
