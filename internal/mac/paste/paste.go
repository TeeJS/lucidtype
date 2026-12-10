//go:build darwin

// Package paste is LucidType's copy / focus / paste layer for macOS: the
// Mac twin of paster.go and the clipboard half of cleanup.go.
//
//	Windows (root package)                   macOS (this package)
//	--------------------------------------   ------------------------------------
//	GetForegroundWindow                      FrontmostApp
//	SetForegroundWindow + AttachThreadInput  Activate
//	sendCtrlC + waitClipboardChanged         CopySelection (Cmd+C + changeCount)
//	readClipboardText / writeClipboardText   ReadText / WriteText
//	sendCtrlV                                PasteCmdV
//	(nothing: Windows needs no grant)        AXTrusted / OpenAccessibilitySettings
//
// # Accessibility: the permission everything here depends on
//
// macOS silently DROPS synthetic keystrokes (our Cmd+C and Cmd+V) from any
// app the user hasn't approved in System Settings > Privacy & Security >
// Accessibility. There's no error: the keys just never arrive. So check
// AXTrusted at startup and, if it's false, send the user to the right page
// with OpenAccessibilitySettings. The grant belongs to the app's code
// signature: a signed LucidType.app keeps it across updates; an unsigned
// dev build loses it every time it's rebuilt.
//
// # The activate-BEFORE-hide rule (review window → Apply)
//
// Since macOS 14, switching apps is "cooperative": only the app that is
// active right now can hand focus to another app. So on Apply:
//
//  1. Activate(source) while OUR review window is still showing (we're
//     the active app, so macOS honours it);
//  2. THEN hide our window;
//  3. check FrontmostApp() really is the source, and only then
//  4. WriteText + PasteCmdV.
//
// Hide first and macOS picks some other app to activate (in testing: a
// system notification), Activate(source) is refused, and Cmd+V would land
// in the wrong app. Step 3 is the safety net: if the source isn't in front,
// don't paste. Same for Cancel: Activate(source), then hide.
//
// Showing our window is the mirror image: macOS gives a background app
// focus when the user pressed a real hotkey (that counts as intent). A
// synthetic key press from a test script does NOT count, so automated
// tests see the window come up without focus; real presses get focus.
package paste

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework ApplicationServices

#import <AppKit/AppKit.h>
#import <ApplicationServices/ApplicationServices.h>
#include <stdlib.h>
#include <string.h>

static int ltAXTrusted(int prompt) {
	NSDictionary *opts = @{(__bridge NSString *)kAXTrustedCheckOptionPrompt: @(prompt ? YES : NO)};
	return AXIsProcessTrustedWithOptions((__bridge CFDictionaryRef)opts) ? 1 : 0;
}

// Post-event access is the narrower TCC service behind CGEventPost: "may this
// app send keystrokes". Unlike the AX check, the request reliably makes macOS
// show its prompt AND list the app (switched off) in Settings.
static int ltPostEventAllowed(void) { return CGPreflightPostEventAccess() ? 1 : 0; }
// ltRequestPermission asks macOS for both forms of the keystroke permission:
// the Accessibility prompt and the post-event request. It runs them on the
// main thread (AppKit's thread), where Apple's own examples call them;
// from another thread macOS may silently skip the prompt.
static int ltRequestPermission(void) {
	__block int ok = 0;
	void (^ask)(void) = ^{
		NSDictionary *opts = @{(__bridge NSString *)kAXTrustedCheckOptionPrompt: @YES};
		int ax = AXIsProcessTrustedWithOptions((__bridge CFDictionaryRef)opts) ? 1 : 0;
		int pe = CGRequestPostEventAccess() ? 1 : 0;
		ok = ax || pe;
	};
	if ([NSThread isMainThread]) {
		ask();
	} else {
		dispatch_sync(dispatch_get_main_queue(), ask);
	}
	return ok;
}

// --- macOS 27.3+: "System & App Protection Override" ---
//
// On 27.3 Apple stopped letting apps prompt for this permission or add
// themselves to its list (tccd: "kTCCServiceAccessibility does not allow
// prompting"); the user adds the app with "+". Adding it offers "Choose
// Apps" (control only listed apps: AXIsProcessTrusted still says yes, but
// keystrokes into other apps are silently dropped) or "Override System
// Protections" (all apps, what pasting anywhere needs). The full grant is
// tested by asking about every target app at once, "*". The constant for
// that key isn't in the 27.2 SDK, so the string is spelled out. (Source:
// VoiceInk PR #1096; Cap PR #4424 measured the no-prompt behaviour.)

static int ltIs273OrLater(void) {
	NSOperatingSystemVersion v = {27, 3, 0};
	return [[NSProcessInfo processInfo] isOperatingSystemAtLeastVersion:v] ? 1 : 0;
}

// ltAXCanControl: may LucidType send keystrokes to the app with this bundle
// id? With "Choose Apps" that's true only for the apps the user listed.
static int ltAXCanControl(const char *bundle) {
	NSDictionary *opts = @{@"AXTrustedCheckOptionTargetBundleIdentifier": [NSString stringWithUTF8String:bundle]};
	return AXIsProcessTrustedWithOptions((__bridge CFDictionaryRef)opts) ? 1 : 0;
}

static int ltAXFullAccess(void) {
	NSDictionary *opts = @{@"AXTrustedCheckOptionTargetBundleIdentifier": @"*"};
	return AXIsProcessTrustedWithOptions((__bridge CFDictionaryRef)opts) ? 1 : 0;
}

// ltRevealApp opens a Finder window with this app selected, so the user can
// drag it into the Accessibility list if macOS didn't add it.
static void ltRevealApp(void) {
	NSURL *app = [[NSBundle mainBundle] bundleURL];
	[[NSWorkspace sharedWorkspace] activateFileViewerSelectingURLs:@[app]];
}

static void ltOpenAccessibilitySettings(void) {
	NSURL *url = [NSURL URLWithString:
		@"x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility"];
	[[NSWorkspace sharedWorkspace] openURL:url];
}

static long ltChangeCount(void) {
	return (long)[[NSPasteboard generalPasteboard] changeCount];
}

// Returns a malloc'd UTF-8 copy (Go frees it), or NULL if there's no text.
static char *ltReadText(void) {
	NSString *s = [[NSPasteboard generalPasteboard] stringForType:NSPasteboardTypeString];
	return s ? strdup([s UTF8String]) : NULL;
}

static int ltWriteText(const char *utf8) {
	NSPasteboard *pb = [NSPasteboard generalPasteboard];
	[pb clearContents];
	return [pb setString:[NSString stringWithUTF8String:utf8]
	             forType:NSPasteboardTypeString] ? 1 : 0;
}

// Empties the clipboard (the Mac twin of Win32 EmptyClipboard).
static void ltClear(void) { [[NSPasteboard generalPasteboard] clearContents]; }

// Fills pid and a malloc'd name for the app the user is working in.
static void ltFrontmost(int *pid, char **name, char **bundle) {
	NSRunningApplication *app = [[NSWorkspace sharedWorkspace] frontmostApplication];
	*pid = app ? (int)app.processIdentifier : 0;
	NSString *n = app.localizedName ?: @"";
	*name = strdup([n UTF8String]);
	NSString *b = app.bundleIdentifier ?: @"";
	*bundle = strdup([b UTF8String]);
}

static int ltActivate(int pid) {
	NSRunningApplication *app =
		[NSRunningApplication runningApplicationWithProcessIdentifier:(pid_t)pid];
	if (app == nil) return 0;
	if (@available(macOS 14.0, *)) {
		// Cooperative activation: we (the active app) yield to it, then it
		// activates. Only works while we ARE the active app; see package doc.
		[NSApp yieldActivationToApplication:app];
		return [app activateWithOptions:0] ? 1 : 0;
	}
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
	return [app activateWithOptions:NSApplicationActivateIgnoringOtherApps] ? 1 : 0;
#pragma clang diagnostic pop
}

// ltSendCmdKey posts key-down + key-up of one key with ONLY Command held.
// The flags are set on each event explicitly, so modifiers the user is still
// physically holding from the hotkey chord (Ctrl+Shift…) are NOT mixed in:
// the target app sees exactly Cmd+C / Cmd+V. This is the Mac version of the
// Windows "neutralize held chord modifiers" fix in sendCtrlV.
// A private event source keeps our events independent of the real keyboard
// state for the same reason.
//
// WHERE we post matters too. macOS has two injection points: the HID tap
// (as if from the keyboard hardware) and the session tap (just above it).
// Events posted at the HID tap get the session's currently held modifiers
// merged back in. Tested with Ctrl (or Ctrl+Shift) held: a HID-tap Cmd+C
// arrived as Ctrl+Cmd+C and copied nothing. The same event posted at the
// session tap arrived as plain Cmd+C every time. Dictation pastes while
// the user is still HOLDING the hotkey, so this is the case that matters.
static void ltSendCmdKey(int keycode) {
	CGEventSourceRef src = CGEventSourceCreate(kCGEventSourceStatePrivate);
	CGEventRef down = CGEventCreateKeyboardEvent(src, (CGKeyCode)keycode, true);
	CGEventRef up   = CGEventCreateKeyboardEvent(src, (CGKeyCode)keycode, false);
	CGEventSetFlags(down, kCGEventFlagMaskCommand);
	CGEventSetFlags(up,   kCGEventFlagMaskCommand);
	CGEventPost(kCGSessionEventTap, down);
	CGEventPost(kCGSessionEventTap, up);
	CFRelease(down);
	CFRelease(up);
	if (src) CFRelease(src);
}
*/
import "C"

import (
	"errors"
	"fmt"
	"os"
	"time"
	"unsafe"
)

// macOS virtual key codes for the two keys we press (kVK_ANSI_C / _V).
const (
	keyC = 0x08
	keyV = 0x09
)

// App identifies a running application by process ID. Name is for logs.
type App struct {
	PID      int
	Name     string
	BundleID string
}

// IsSelf reports whether app is LucidType itself (e.g. the hotkey was
// pressed while our own window was in front, which should be ignored).
func (a App) IsSelf() bool { return a.PID == os.Getpid() }

// FrontmostApp is the app the user is working in right now. Call it the
// moment the hotkey fires, before we show anything, and remember it: it's
// where the result gets pasted back.
func FrontmostApp() App {
	var pid C.int
	var name, bundle *C.char
	C.ltFrontmost(&pid, &name, &bundle)
	defer C.free(unsafe.Pointer(name))
	defer C.free(unsafe.Pointer(bundle))
	return App{PID: int(pid), Name: C.GoString(name), BundleID: C.GoString(bundle)}
}

// Activate brings app to the front with keyboard focus. Returns false if
// macOS refused or the app has quit. Call it BEFORE hiding the review
// window (see the package doc), then confirm with FrontmostApp.
func Activate(app App) bool { return C.ltActivate(C.int(app.PID)) == 1 }

// ChangeCount is the clipboard's change counter: it goes up by one every
// time anything writes the clipboard (the Mac's GetClipboardSequenceNumber).
func ChangeCount() int64 { return int64(C.ltChangeCount()) }

// ErrNothingCopied means Cmd+C didn't change the clipboard in time: usually
// nothing was selected, or Accessibility isn't granted (keys dropped).
var ErrNothingCopied = errors.New("paste: Cmd+C didn't change the clipboard (nothing selected, or Accessibility not granted)")

// ErrNoText means the clipboard changed but holds no plain text (an image…).
var ErrNoText = errors.New("paste: clipboard has no text")

// CopySelection presses Cmd+C in the frontmost app and returns the copied
// text. It reads the clipboard counter first and waits up to timeout for
// it to move, so we never act on stale text left from an earlier copy:
// the same guard the Windows build does with the sequence number.
// The selection stays highlighted, which is what lets PasteCmdV replace
// it in place later.
func CopySelection(timeout time.Duration) (string, error) {
	before := ChangeCount()
	C.ltSendCmdKey(keyC)
	if !waitForChange(ChangeCount, before, timeout, pollInterval) {
		return "", ErrNothingCopied
	}
	text, ok := ReadText()
	if !ok {
		return "", ErrNoText
	}
	return text, nil
}

// ReadText returns the clipboard's plain text, if it has any.
func ReadText() (string, bool) {
	cs := C.ltReadText()
	if cs == nil {
		return "", false
	}
	defer C.free(unsafe.Pointer(cs))
	return C.GoString(cs), true
}

// WriteText replaces the clipboard with plain text. Like the Windows build's
// default, we leave our text on the clipboard afterwards: restoring the old
// clipboard can race the target app's paste on DLP-monitored machines.
func WriteText(s string) error {
	cs := C.CString(s)
	defer C.free(unsafe.Pointer(cs))
	if C.ltWriteText(cs) != 1 {
		return errors.New("paste: couldn't write the clipboard")
	}
	return nil
}

// PasteCmdV presses Cmd+V in the frontmost app (Command only; see
// ltSendCmdKey for why held hotkey modifiers can't leak in).
func PasteCmdV() { C.ltSendCmdKey(keyV) }

// SendCmdC presses Cmd+C in the frontmost app, nothing else. CopySelection
// is the all-in-one version; this is for callers that do their own
// clipboard-change check (LucidType's shared cleanup flow).
func SendCmdC() { C.ltSendCmdKey(keyC) }

// Clear empties the clipboard.
func Clear() { C.ltClear() }

// WaitFrontmost waits (up to timeout) until app is the frontmost app, and
// reports whether it got there. Call it OFF the main thread: macOS updates
// "frontmost" through the main run loop, so polling there would never see
// the change. The activation itself (Activate) must happen while OUR window
// is still the active one: since macOS 14 an app can only hand activation
// to another app while it is active itself ("cooperative activation").
func WaitFrontmost(app App, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if FrontmostApp().PID == app.PID {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// AXTrusted reports whether LucidType may send keystrokes (Accessibility).
// With prompt=true macOS also shows its own "allow?" dialog (once per app).
func AXTrusted(prompt bool) bool {
	p := 0
	if prompt {
		p = 1
	}
	return C.ltAXTrusted(C.int(p)) == 1
}

// Permission is how far macOS lets LucidType send keystrokes.
type Permission int

const (
	NotGranted     Permission = iota
	ChosenAppsOnly            // 27.3+ "Choose Apps": only listed apps; pastes elsewhere are dropped
	Granted                   // may send keystrokes to any app
)

func (p Permission) String() string {
	switch p {
	case Granted:
		return "granted"
	case ChosenAppsOnly:
		return "chosen-apps-only"
	}
	return "not-granted"
}

// CanPrompt reports whether macOS still lets an app ask for the keystroke
// permission itself. False from macOS 27.3: the user adds the app with "+".
func CanPrompt() bool { return C.ltIs273OrLater() == 0 }

// KeystrokePermission reports the grant. It never prompts.
func KeystrokePermission() Permission {
	if C.ltIs273OrLater() == 1 {
		if !AXTrusted(false) {
			return NotGranted
		}
		if C.ltAXFullAccess() == 1 {
			return Granted
		}
		return ChosenAppsOnly
	}
	if AXTrusted(false) || C.ltPostEventAllowed() == 1 {
		return Granted
	}
	return NotGranted
}

// CanPostEvents reports whether LucidType may send keystrokes to any app.
func CanPostEvents() bool { return KeystrokePermission() == Granted }

// CanControl reports whether LucidType may send keystrokes to app. With the
// full grant (or before macOS 27.3) that's every app; with macOS 27.3's
// "Choose Apps" it's only the apps the user put on LucidType's list.
func CanControl(app App) bool {
	switch KeystrokePermission() {
	case Granted:
		return true
	case ChosenAppsOnly:
		if app.BundleID == "" {
			return false
		}
		cs := C.CString(app.BundleID)
		defer C.free(unsafe.Pointer(cs))
		return C.ltAXCanControl(cs) == 1
	}
	return false
}

// RequestPostEvents asks macOS for the keystroke permission where macOS
// still allows that (before 27.3: Apple's own box, which also lists the
// app). On 27.3+ it does nothing; the user adds LucidType with "+".
// Returns true if granted.
func RequestPostEvents() bool {
	if CanPrompt() {
		C.ltRequestPermission()
	}
	return CanPostEvents()
}

// PermissionState describes the grant, for the log.
func PermissionState() string {
	return fmt.Sprintf("keystrokes=%s (macOS 27.3+ rules: %v)", KeystrokePermission(), !CanPrompt())
}

// RevealApp opens Finder with LucidType.app selected (for dragging it into
// the Accessibility list by hand).
func RevealApp() { C.ltRevealApp() }

// OpenAccessibilitySettings opens System Settings straight at the
// Accessibility list, where the user switches LucidType on.
func OpenAccessibilitySettings() { C.ltOpenAccessibilitySettings() }
