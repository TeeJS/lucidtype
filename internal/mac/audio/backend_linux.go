//go:build linux

package audio

/*
#include <stdlib.h>
*/
import "C"

import (
	"errors"
	"unsafe"

	"github.com/gen2brain/malgo"
)

// On Linux this package (named for the Mac, where it started) records
// through PulseAudio's interface, which PipeWire also provides (KDE on
// Ubuntu 26.04 runs pipewire-pulse). ALSA is the fallback when no sound
// server answers. Device IDs are PulseAudio source names, which stay the
// same across reboots.
var backends = []malgo.Backend{malgo.BackendPulseaudio, malgo.BackendAlsa}

const backendName = "PulseAudio"

// Linux has no per-app microphone permission for a normal (non-sandboxed)
// app, so recording is always allowed. These mirror permission.go's names
// so stream.go is the same code on both systems.
type AuthStatus int

const Authorized AuthStatus = 3

func (AuthStatus) String() string { return "allowed" }

// MicAuthorization is always Authorized on Linux.
func MicAuthorization() AuthStatus { return Authorized }

// ErrMicNotAuthorized is never returned on Linux; it exists for stream.go.
var ErrMicNotAuthorized = errors.New("audio: Microphone permission not granted")

// ErrDeviceNotFound: the stored mic ID isn't plugged in right now.
var ErrDeviceNotFound = errors.New("audio: microphone not found")

// freeDeviceIDPointer frees the C copy malgo's DeviceID.Pointer() made.
func freeDeviceIDPointer(p unsafe.Pointer) {
	if p != nil {
		C.free(p)
	}
}
