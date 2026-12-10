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

static int ltMakeNonActivating(uintptr_t p, double r, double g, double b, double a) {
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
	// Round the window itself (the pill's own drawing is square): a clear,
	// non-opaque window whose content layer is clipped to rounded corners.
	// 8 pt matches Windows 11's own window rounding (DWM "round").
	w.opaque = NO;
	w.backgroundColor = NSColor.clearColor;
	NSView *v = w.contentView;
	v.wantsLayer = YES;
	v.layer.cornerRadius = 8.0;
	v.layer.masksToBounds = YES;
	// The contrasting border (T.J. #648): drawn by this same rounded layer,
	// above the pill's own drawing, so it follows the corners exactly.
	v.layer.borderWidth = 1.0;
	v.layer.borderColor = [NSColor colorWithSRGBRed:r green:g blue:b alpha:a].CGColor;
	[w invalidateShadow];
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
// ltClampToArea keeps a frame of size sz inside the remembered area.
static NSPoint ltClampToArea(NSPoint o, NSSize sz) {
	NSRect a = ltPillArea;
	if (a.size.width <= 0) {
		a = NSScreen.mainScreen.visibleFrame;
	}
	o.x = MAX(NSMinX(a), MIN(o.x, NSMaxX(a) - sz.width));
	o.y = MAX(NSMinY(a), MIN(o.y, NSMaxY(a) - sz.height));
	return o;
}

// Dragging: follow the cursor's SCREEN position from where the drag
// started (not Fyne's in-window deltas, which jump once the window moves
// under the pointer). Both points are Cocoa screen coordinates, so the
// difference needs no flip.
static NSPoint ltDragMouse0, ltDragOrigin0;

static int ltLeftButtonDown(void) { return ([NSEvent pressedMouseButtons] & 1) ? 1 : 0; }

static void ltDragStart(uintptr_t p) {
	NSWindow *w = (__bridge NSWindow *)(void *)p;
	ltDragMouse0 = [NSEvent mouseLocation];
	ltDragOrigin0 = w.frame.origin;
}

static void ltDragMove(uintptr_t p) {
	NSWindow *w = (__bridge NSWindow *)(void *)p;
	NSPoint m = [NSEvent mouseLocation];
	NSPoint o = NSMakePoint(ltDragOrigin0.x + (m.x - ltDragMouse0.x),
		ltDragOrigin0.y + (m.y - ltDragMouse0.y));
	[w setFrameOrigin:ltClampToArea(o, w.frame.size)];
}

// ltPillFraction: where the pill sits in the remembered area, as the
// shared convention (config.go PillPos): fx = left edge's share of the
// free width; fy = bottom edge's height above the area's bottom, as a
// share of the area's height.
static int ltPillFraction(uintptr_t p, double *fx, double *fy) {
	NSWindow *w = (__bridge NSWindow *)(void *)p;
	NSRect a = ltPillArea, f = w.frame;
	if (a.size.width <= 0 || a.size.height <= 0) {
		return 0;
	}
	double free = a.size.width - f.size.width;
	*fx = free > 0 ? (f.origin.x - NSMinX(a)) / free : 0.5;
	*fy = (f.origin.y - NSMinY(a)) / a.size.height;
	*fx = MAX(0, MIN(1, *fx));
	*fy = MAX(0, MIN(1, *fy));
	return 1;
}

// ltPlaceAtFraction: the reverse of ltPillFraction, clamped so the whole
// pill stays on screen. Keeping the bottom edge means a growing pill
// (the Style menu) grows upward, as at the default spot.
static void ltPlaceAtFraction(uintptr_t p, double width, double fx, double fy) {
	NSWindow *w = (__bridge NSWindow *)(void *)p;
	NSRect a = ltPillArea;
	if (a.size.width <= 0) {
		a = NSScreen.mainScreen.visibleFrame;
	}
	NSPoint o = NSMakePoint(NSMinX(a) + fx * (a.size.width - width), NSMinY(a) + fy * a.size.height);
	[w setFrameOrigin:ltClampToArea(o, NSMakeSize(width, w.frame.size.height))];
}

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

import (
	"image/color"
	"unsafe"
)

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
//
// border is the colour of the pill's 1 pt outline.
func MakePillNonActivating(nsWindow uintptr, border color.Color) bool {
	if nsWindow == 0 {
		return false
	}
	C.ltRememberPillScreen()
	r, g, b, a := border.RGBA() // 16-bit, alpha-premultiplied
	f := func(v uint32) C.double { return C.double(float64(v) / 0xffff) }
	if a == 0 {
		return C.ltMakeNonActivating(C.uintptr_t(nsWindow), 0, 0, 0, 0) == 1
	}
	// Un-premultiply for NSColor.
	return C.ltMakeNonActivating(C.uintptr_t(nsWindow),
		f(r*0xffff/a), f(g*0xffff/a), f(b*0xffff/a), f(a)) == 1
}

// PlacePill puts the pill at the bottom centre of the remembered screen,
// gap points above the Dock. width is in points. Main thread only.
func PlacePill(nsWindow uintptr, width, gap float64) {
	if nsWindow == 0 {
		return
	}
	C.ltPlaceBottomCentre(C.uintptr_t(nsWindow), C.double(width), C.double(gap))
}

// PillDragStart records where a drag of the pill began. Main thread only.
func PillDragStart(nsWindow uintptr) {
	if nsWindow != 0 {
		C.ltDragStart(C.uintptr_t(nsWindow))
	}
}

// LeftButtonDown reports whether the left mouse button is held right now
// (read from the system, so it works without any events reaching us).
func LeftButtonDown() bool { return C.ltLeftButtonDown() == 1 }

// PillDragMove moves the pill to follow the cursor since PillDragStart,
// kept on its screen. It never activates LucidType. Main thread only.
func PillDragMove(nsWindow uintptr) {
	if nsWindow != 0 {
		C.ltDragMove(C.uintptr_t(nsWindow))
	}
}

// PillFraction reports the pill's spot as the shared fractions (see
// config.go PillPos); ok is false if the screen is unknown. Main thread only.
func PillFraction(nsWindow uintptr) (fx, fy float64, ok bool) {
	if nsWindow == 0 {
		return 0, 0, false
	}
	var cx, cy C.double
	if C.ltPillFraction(C.uintptr_t(nsWindow), &cx, &cy) == 0 {
		return 0, 0, false
	}
	return float64(cx), float64(cy), true
}

// PlacePillAt puts the pill at saved fractions (see PillFraction) on the
// remembered screen, kept fully on it. width is in points. Main thread only.
func PlacePillAt(nsWindow uintptr, width, fx, fy float64) {
	if nsWindow != 0 {
		C.ltPlaceAtFraction(C.uintptr_t(nsWindow), C.double(width), C.double(fx), C.double(fy))
	}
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
