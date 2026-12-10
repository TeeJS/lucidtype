//go:build darwin

// Package appkit holds the few AppKit calls LucidType's portable UI needs on
// macOS that Fyne doesn't offer: pulling a window in front of the app the
// user is working in, and the system alert sound.
package appkit

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit

#import <AppKit/AppKit.h>
#include <stdlib.h>
#include <stdint.h>

// Brings our window to the front AND gives it keyboard focus. Must run on
// the main thread. A global hotkey arrives while another app is active, so
// LucidType is a background app at that moment: activate ourselves first,
// then order the window front. (The Mac twin of the Windows build's
// bringToFront + forceForeground.) Proven in the Fyne spike: after a real
// hotkey press macOS grants the activation and the window becomes key.
static void ltRaiseWindow(uintptr_t nswindow) {
	NSWindow *win = (__bridge NSWindow *)(void *)nswindow;
	if (@available(macOS 14.0, *)) {
		[NSApp activate];
	} else {
		[NSApp activateIgnoringOtherApps:YES];
	}
	[win makeKeyAndOrderFront:nil];
	[win orderFrontRegardless];
}

static int ltIsKey(uintptr_t nswindow) {
	return [(__bridge NSWindow *)(void *)nswindow isKeyWindow] ? 1 : 0;
}

static void ltBeep(void) { NSBeep(); }

// ltOpenURL opens a web link in the default browser through Launch
// Services (NSWorkspace), in-process: no child process is started.
static void ltOpenURL(const char *u) {
	NSURL *url = [NSURL URLWithString:[NSString stringWithUTF8String:u]];
	if (url != nil) {
		[[NSWorkspace sharedWorkspace] openURL:url];
	}
}
*/
import "C"

import "unsafe"

// RaiseWindow brings the NSWindow (from Fyne's driver.MacWindowContext) to
// the front with keyboard focus. Main thread only: call it from Fyne's
// RunNative callback.
func RaiseWindow(nsWindow uintptr) {
	if nsWindow == 0 {
		return
	}
	C.ltRaiseWindow(C.uintptr_t(nsWindow))
}

// IsKeyWindow reports whether the window has keyboard focus (for the log).
// Main thread only.
func IsKeyWindow(nsWindow uintptr) bool {
	return nsWindow != 0 && C.ltIsKey(C.uintptr_t(nsWindow)) == 1
}

// Beep plays the user's system alert sound (System Settings → Sound),
// at the alert volume they chose. Returns immediately.
func Beep() { C.ltBeep() }

// OpenURL opens a web link in the user's default browser.
func OpenURL(u string) {
	cs := C.CString(u)
	defer C.free(unsafe.Pointer(cs))
	C.ltOpenURL(cs)
}
