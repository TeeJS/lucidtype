//go:build linux

// instance_linux.go: only one LucidType per settings file. A second copy
// would fight the first for the hotkeys and the microphone.
//
// The guard is a lock on a file beside config.json (flock). The kernel
// drops the lock when the process ends, however it ends, so a crash never
// leaves LucidType locked out.
package main

import (
	"log"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// singleInstanceLock stays open for the life of the process: closing it
// would release the lock.
var singleInstanceLock *os.File

// acquireSingleInstance reports whether this is the only LucidType using
// cfgPath. If the lock file can't be opened at all, it lets LucidType run
// (better two copies than none).
func acquireSingleInstance(cfgPath string) bool {
	f, err := os.OpenFile(cfgPath+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		log.Printf("instance: couldn't open the lock file (%v); continuing without the guard", err)
		return true
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		return false
	}
	singleInstanceLock = f
	return true
}

// showAlreadyRunning tells the user why the second copy closed at once.
// The tray isn't up yet, so this goes straight to the desktop's
// notification service (linuxNotify, in portal_linux.go).
func showAlreadyRunning() {
	linuxNotify("LucidType is already running",
		"Look for its icon in the system tray. Settings is on that icon's menu.", 8*time.Second)
}
