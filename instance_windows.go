//go:build windows

package main

import (
	"crypto/sha1"
	"encoding/hex"
	"strings"

	"golang.org/x/sys/windows"
)

// singleInstanceMutex is held for the life of the process (never closed),
// so Windows releases it when LucidType exits, even after a crash.
var singleInstanceMutex windows.Handle

// acquireSingleInstance reports whether this is the only LucidType running
// with this config file. Two copies would both register the same hotkeys
// and fight over the clipboard. A named mutex is an ordinary Win32 object:
// no socket, no hook. The name includes a hash of the config path, so a
// separate copy (another folder, its own config) can still run alongside.
func acquireSingleInstance(cfgPath string) bool {
	markRunningForInstaller()
	sum := sha1.Sum([]byte(strings.ToLower(cfgPath)))
	name, err := windows.UTF16PtrFromString(`Local\LucidType-` + hex.EncodeToString(sum[:8]))
	if err != nil {
		return true
	}
	h, err := windows.CreateMutex(nil, false, name)
	if err == windows.ERROR_ALREADY_EXISTS {
		return false
	}
	if err != nil {
		return true // can't tell; don't block startup over it
	}
	singleInstanceMutex = h
	return true
}

// runningMutexName is a second mutex with a FIXED name, for the installer.
// The installer can't replace lucidtype.exe while it is running, so it looks
// for this name (RUNNING_MUTEX in packaging/windows/lucidtype.nsi) and asks the
// user to quit LucidType first. The single-instance mutex above can't serve:
// its name depends on where config.json is. Keep the two names in step with
// the .nsi file.
const runningMutexName = `Local\LucidType-Running`

// runningMutex is held for the life of the process, like the one above.
var runningMutex windows.Handle

// markRunningForInstaller creates (or joins) the fixed-name mutex. Any number
// of LucidType copies may hold it at once; it only says "one is running".
// A failure is ignored: the worst case is the installer not noticing.
func markRunningForInstaller() {
	name, err := windows.UTF16PtrFromString(runningMutexName)
	if err != nil {
		return
	}
	// When the mutex already exists, CreateMutex still returns a usable
	// handle together with ERROR_ALREADY_EXISTS, so keep it either way.
	h, err := windows.CreateMutex(nil, false, name)
	if h != 0 && (err == nil || err == windows.ERROR_ALREADY_EXISTS) {
		runningMutex = h
	}
}

// showAlreadyRunning tells the user why nothing new appeared.
func showAlreadyRunning() {
	title, _ := windows.UTF16PtrFromString("LucidType")
	msg, _ := windows.UTF16PtrFromString("LucidType is already running.\n\n" +
		"Look for its icon in the system tray (click the ^ arrow at the bottom right of the screen). " +
		"Right-click it for Settings.")
	windows.MessageBox(0, msg, title, windows.MB_OK|windows.MB_ICONINFORMATION)
}
