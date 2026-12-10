//go:build darwin

// instance_darwin.go: the Mac twin of instance_windows.go. One LucidType per
// config: a second copy (a second .app somewhere, or the binary started by
// hand) would register the same hotkeys and fight the first over the
// clipboard. Finder alone usually just brings the running copy forward, but
// it doesn't stop a copy at another path.
//
// How: an exclusive, non-blocking flock on a lock file next to config.json.
// The kernel drops the lock when the process exits, even on a crash, so a
// stale file never blocks the next start.
package main

/*
#cgo LDFLAGS: -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>

// ltNotice shows a plain alert box. CFUserNotification works before any
// app/window exists (we haven't started Fyne yet), which NSAlert doesn't.
static void ltNotice(const char *title, const char *msg) {
	CFStringRef t = CFStringCreateWithCString(NULL, title, kCFStringEncodingUTF8);
	CFStringRef m = CFStringCreateWithCString(NULL, msg, kCFStringEncodingUTF8);
	CFUserNotificationDisplayNotice(0, kCFUserNotificationNoteAlertLevel, NULL, NULL, NULL, t, m, CFSTR("OK"));
	CFRelease(t);
	CFRelease(m);
}
*/
import "C"

import (
	"log"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

// singleInstanceLock stays open for the whole run: closing it would release
// the lock.
var singleInstanceLock *os.File

// acquireSingleInstance returns false if another LucidType using the same
// config is already running.
func acquireSingleInstance(cfgPath string) bool {
	dir := filepath.Dir(cfgPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return true // can't tell; don't block startup over it
	}
	f, err := os.OpenFile(filepath.Join(dir, "lucidtype.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		log.Printf("single-instance: can't open the lock file: %v", err)
		return true
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if err == syscall.EWOULDBLOCK {
			return false
		}
		log.Printf("single-instance: lock failed: %v", err)
		return true
	}
	singleInstanceLock = f
	return true
}

// showAlreadyRunning tells the user why nothing new appeared.
func showAlreadyRunning() {
	title := C.CString("LucidType")
	msg := C.CString("LucidType is already running.\n\nLook for its icon in the menu bar at the top right of the screen. Click it for Settings.")
	defer C.free(unsafe.Pointer(title))
	defer C.free(unsafe.Pointer(msg))
	C.ltNotice(title, msg)
}
