//go:build linux

// pill_linux.go: the recording bar's window handling on Linux.
//
// Wayland gives an ordinary app no say over where its window goes, whether
// it takes focus, or where the mouse is outside it. So for now the bar is a
// normal small window: the desktop places it, and it can't be dragged by
// LucidType's own code (drag it by KDE's usual Meta+drag).
package main

import "fyne.io/fyne/v2"

func makePillNonActivating(fyne.Window) {}
func placePill(fyne.Window, fyne.Size)  {}
func pillDragStart(fyne.Window)         {}
func pillDragMove(fyne.Window)          {}
func pillPrimaryButtonDown() bool       { return false }

// pillPositionFraction: the position can't be read on Wayland.
func pillPositionFraction(fyne.Window) (fx, fy float64, ok bool) { return 0, 0, false }
