//go:build darwin

package audio

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AVFoundation -framework AppKit

#import <AVFoundation/AVFoundation.h>
#import <AppKit/AppKit.h>
#include <stdlib.h>

// 0 not determined, 1 restricted, 2 denied, 3 authorized (AVAuthorizationStatus).
static int ltMicStatus(void) {
	return (int)[AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio];
}

// ltMicRequest shows macOS's "allow microphone?" prompt (only if the user
// hasn't answered before) and waits for the answer. 1 = allowed.
static int ltMicRequest(void) {
	dispatch_semaphore_t done = dispatch_semaphore_create(0);
	__block BOOL granted = NO;
	[AVCaptureDevice requestAccessForMediaType:AVMediaTypeAudio
	                         completionHandler:^(BOOL ok) {
		granted = ok;
		dispatch_semaphore_signal(done);
	}];
	dispatch_semaphore_wait(done, DISPATCH_TIME_FOREVER);
	return granted ? 1 : 0;
}

static void ltOpenMicSettings(void) {
	NSURL *url = [NSURL URLWithString:
		@"x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone"];
	[[NSWorkspace sharedWorkspace] openURL:url];
}
*/
import "C"

import (
	"errors"
	"unsafe"
)

// AuthStatus is the state of the Microphone permission for LucidType.
type AuthStatus int

const (
	NotDetermined AuthStatus = 0 // never asked: RequestMicAccess will prompt
	Restricted    AuthStatus = 1 // blocked by a device-management profile
	Denied        AuthStatus = 2 // the user said no: send them to Settings
	Authorized    AuthStatus = 3 // OK to record
)

func (s AuthStatus) String() string {
	switch s {
	case NotDetermined:
		return "not asked yet"
	case Restricted:
		return "restricted by device management"
	case Denied:
		return "denied"
	case Authorized:
		return "allowed"
	}
	return "unknown"
}

// ErrMicNotAuthorized: Open won't record without the Microphone permission
// (macOS would hand us silence instead of an error).
var ErrMicNotAuthorized = errors.New("audio: Microphone permission not granted")

// ErrDeviceNotFound: the stored mic ID isn't plugged in right now.
var ErrDeviceNotFound = errors.New("audio: microphone not found")

// MicAuthorization reports the current Microphone permission. It never
// shows a prompt.
func MicAuthorization() AuthStatus { return AuthStatus(C.ltMicStatus()) }

// RequestMicAccess shows macOS's permission prompt if the user hasn't
// answered yet, waits for the answer, and returns whether recording is
// allowed. If they already answered, it returns that answer without a
// prompt (macOS asks only once; after a "no", use OpenMicrophoneSettings).
// Blocks until answered, so don't call it on the main (UI) thread.
func RequestMicAccess() bool { return C.ltMicRequest() == 1 }

// OpenMicrophoneSettings opens System Settings at Privacy & Security >
// Microphone, where the user can switch LucidType on.
func OpenMicrophoneSettings() { C.ltOpenMicSettings() }

// freeDeviceIDPointer frees the C copy malgo's DeviceID.Pointer() made.
func freeDeviceIDPointer(p unsafe.Pointer) {
	if p != nil {
		C.free(p)
	}
}
