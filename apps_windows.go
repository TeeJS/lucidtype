// apps_windows.go: the title of the window the user is working in.
package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

const canReadWindowTitle = true

var procGetWindowText = user32.NewProc("GetWindowTextW")

func appTitle(src sourceApp) string {
	var buf [512]uint16
	n, _, _ := procGetWindowText.Call(uintptr(src), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf[:n])
}
