//go:build darwin

package audio

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework CoreAudio -framework CoreFoundation

#import <CoreAudio/CoreAudio.h>

// ltDevice finds the CoreAudio device number for a UID ("" = default input).
static AudioObjectID ltDevice(const char *uid) {
	AudioObjectID dev = kAudioObjectUnknown;
	UInt32 size = sizeof(dev);
	if (uid[0] == 0) {
		AudioObjectPropertyAddress a = { kAudioHardwarePropertyDefaultInputDevice,
			kAudioObjectPropertyScopeGlobal, kAudioObjectPropertyElementMain };
		if (AudioObjectGetPropertyData(kAudioObjectSystemObject, &a, 0, NULL, &size, &dev) != noErr)
			return kAudioObjectUnknown;
		return dev;
	}
	CFStringRef s = CFStringCreateWithCString(NULL, uid, kCFStringEncodingUTF8);
	AudioObjectPropertyAddress a = { kAudioHardwarePropertyTranslateUIDToDevice,
		kAudioObjectPropertyScopeGlobal, kAudioObjectPropertyElementMain };
	OSStatus st = AudioObjectGetPropertyData(kAudioObjectSystemObject, &a,
		sizeof(s), &s, &size, &dev);
	CFRelease(s);
	return st == noErr ? dev : kAudioObjectUnknown;
}

// Input volume can live on the "main" element (0, the whole device) or
// only on individual channels (1, 2, …), depending on the hardware. We try
// main first, then channels 1–8.
static AudioObjectPropertyAddress ltVol(UInt32 element) {
	AudioObjectPropertyAddress a = { kAudioDevicePropertyVolumeScalar,
		kAudioDevicePropertyScopeInput, element };
	return a;
}

// 0 = OK, 1 = this device has no settable input volume, 2 = no such device.
static int ltSetInputVolume(const char *uid, Float32 v) {
	AudioObjectID dev = ltDevice(uid);
	if (dev == kAudioObjectUnknown) return 2;
	int set = 0;
	for (UInt32 el = 0; el <= 8; el++) {
		AudioObjectPropertyAddress a = ltVol(el);
		Boolean settable = false;
		if (!AudioObjectHasProperty(dev, &a)) continue;
		if (AudioObjectIsPropertySettable(dev, &a, &settable) != noErr || !settable) continue;
		if (AudioObjectSetPropertyData(dev, &a, 0, NULL, sizeof(v), &v) == noErr) set++;
		if (el == 0 && set) break; // the main control covers every channel
	}
	return set ? 0 : 1;
}

// Reads the main volume, or the first channel's if there's no main one.
static int ltGetInputVolume(const char *uid, Float32 *v) {
	AudioObjectID dev = ltDevice(uid);
	if (dev == kAudioObjectUnknown) return 2;
	for (UInt32 el = 0; el <= 8; el++) {
		AudioObjectPropertyAddress a = ltVol(el);
		UInt32 size = sizeof(*v);
		if (!AudioObjectHasProperty(dev, &a)) continue;
		if (AudioObjectGetPropertyData(dev, &a, 0, NULL, &size, v) == noErr) return 0;
	}
	return 1;
}
*/
import "C"

import (
	"errors"
	"fmt"
	"unsafe"
)

// ErrUnsupported: this mic has no input-volume control macOS lets us set
// (common for USB mics with a hardware gain knob). Settings hides the
// slider when it sees this.
var ErrUnsupported = errors.New("audio: this microphone's input volume can't be set")

// SetInputVolume sets the mic's input level, 0–100 ("" = default mic):
// the same control as the slider in System Settings > Sound > Input.
func SetInputVolume(deviceID string, pct int) error {
	pct = max(0, min(100, pct))
	cs := C.CString(deviceID)
	defer C.free(unsafe.Pointer(cs))
	switch C.ltSetInputVolume(cs, C.Float32(float32(pct)/100)) {
	case 0:
		return nil
	case 2:
		return fmt.Errorf("%w: %q", ErrDeviceNotFound, deviceID)
	}
	return ErrUnsupported
}

// InputVolume reads the mic's current input level, 0–100 ("" = default).
func InputVolume(deviceID string) (int, error) {
	cs := C.CString(deviceID)
	defer C.free(unsafe.Pointer(cs))
	var v C.Float32
	switch C.ltGetInputVolume(cs, &v) {
	case 0:
		return int(float32(v)*100 + 0.5), nil
	case 2:
		return 0, fmt.Errorf("%w: %q", ErrDeviceNotFound, deviceID)
	}
	return 0, ErrUnsupported
}
