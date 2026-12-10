//go:build darwin

// Package appkit holds the few AppKit calls LucidType's portable UI needs on
// macOS that Fyne doesn't offer: pulling a window in front of the app the
// user is working in, and the system alert sound.
package appkit

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework CoreGraphics

#import <AppKit/AppKit.h>
#import <objc/runtime.h>
#import <objc/message.h>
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

// --- The helper pill: a window that never takes focus (proven 2026-12-09) ---
//
// Three pieces, each needed (each was tested without the others):
//  1. (shared code) GLFW's FocusOnShow hint off around Show, or GLFW calls
//     [NSApp activateIgnoringOtherApps:YES] and steals focus at once.
//  2. canBecomeKeyWindow / canBecomeMainWindow = NO, via a runtime subclass
//     of GLFW's own window class (an "isa swizzle": this one window object
//     becomes that subclass; every other window is untouched).
//  3. -_setPreventsActivation:YES, a private AppKit method: without it a
//     click on the pill still activated LucidType (tested: focus moved).
//     Private API is fine for a Developer ID / notarized app, not the App
//     Store. If a future macOS drops it, the pill still works but a click
//     may take focus; we log that.
static BOOL ltNo(id self, SEL _cmd) { return NO; }

static int ltMakeNonActivating(uintptr_t p) {
	NSWindow *w = (__bridge NSWindow *)(void *)p;
	Class base = object_getClass(w);
	if (![NSStringFromClass(base) hasPrefix:@"LTPill_"]) {
		NSString *name = [NSString stringWithFormat:@"LTPill_%s", class_getName(base)];
		Class sub = NSClassFromString(name);
		if (!sub) {
			sub = objc_allocateClassPair(base, [name UTF8String], 0);
			class_addMethod(sub, @selector(canBecomeKeyWindow), (IMP)ltNo, "c@:");
			class_addMethod(sub, @selector(canBecomeMainWindow), (IMP)ltNo, "c@:");
			objc_registerClassPair(sub);
		}
		object_setClass(w, sub);
	}
	SEL pa = NSSelectorFromString(@"_setPreventsActivation:");
	int ok = [w respondsToSelector:pa] ? 1 : 0;
	if (ok) {
		((void (*)(id, SEL, BOOL))objc_msgSend)(w, pa, YES);
	}
	w.level = NSFloatingWindowLevel;
	w.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces |
		NSWindowCollectionBehaviorFullScreenAuxiliary | NSWindowCollectionBehaviorStationary;
	w.hidesOnDeactivate = NO;
	[w orderFrontRegardless];
	return ok;
}

// ltActiveVisibleFrame: the visible area (minus menu bar and Dock) of the
// screen showing the frontmost app's front window, i.e. where the user is
// typing. Window bounds need no permission (only titles would). Falls back
// to the screen under the mouse.
static NSRect ltActiveVisibleFrame(void) {
	pid_t pid = [[NSWorkspace sharedWorkspace] frontmostApplication].processIdentifier;
	CGFloat H = NSScreen.screens[0].frame.size.height;
	NSPoint probe = [NSEvent mouseLocation];
	CFArrayRef list = CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID);
	if (list) {
		for (NSDictionary *d in (__bridge NSArray *)list) {
			if ([d[(id)kCGWindowOwnerPID] intValue] != pid || [d[(id)kCGWindowLayer] intValue] != 0) {
				continue;
			}
			CGRect r;
			if (CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)d[(id)kCGWindowBounds], &r)) {
				probe = NSMakePoint(CGRectGetMidX(r), H - CGRectGetMidY(r)); // CG top-left -> Cocoa bottom-left
				break;
			}
		}
		CFRelease(list);
	}
	for (NSScreen *s in NSScreen.screens) {
		if (NSPointInRect(probe, s.frame)) {
			return s.visibleFrame;
		}
	}
	return NSScreen.mainScreen.visibleFrame;
}

static NSRect ltPillArea;

static void ltRememberPillScreen(void) { ltPillArea = ltActiveVisibleFrame(); }

// ltPlaceBottomCentre: bottom centre of the remembered area, gap points
// above the Dock. Cocoa's origin is bottom-left, so keeping the origin
// while the pill grows (the Style menu) makes it grow upward.
static void ltPlaceBottomCentre(uintptr_t p, double width, double gap) {
	NSWindow *w = (__bridge NSWindow *)(void *)p;
	NSRect a = ltPillArea;
	if (a.size.width <= 0) {
		a = NSScreen.mainScreen.visibleFrame;
	}
	[w setFrameOrigin:NSMakePoint(NSMidX(a) - width / 2, NSMinY(a) + gap)];
}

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

// MakePillNonActivating turns a shown Fyne window into the helper pill: it
// floats on top on every Space and never takes keyboard focus or activates
// LucidType, even when clicked. It also remembers the screen the user is
// working on, for PlacePill. Returns false if macOS lacks the private
// no-activation switch (a click may then take focus). Main thread only.
func MakePillNonActivating(nsWindow uintptr) bool {
	if nsWindow == 0 {
		return false
	}
	C.ltRememberPillScreen()
	return C.ltMakeNonActivating(C.uintptr_t(nsWindow)) == 1
}

// PlacePill puts the pill at the bottom centre of the remembered screen,
// gap points above the Dock. width is in points. Main thread only.
func PlacePill(nsWindow uintptr, width, gap float64) {
	if nsWindow == 0 {
		return
	}
	C.ltPlaceBottomCentre(C.uintptr_t(nsWindow), C.double(width), C.double(gap))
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
