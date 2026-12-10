//go:build darwin

// Package audio is LucidType's microphone layer for macOS: the Mac twin of
// recorder.go's WASAPI capture, audiodevices.go and audiolevel.go.
//
// It does only the platform part: find microphones, open one, and deliver
// a steady stream of 20 ms frames of mono signed 16-bit PCM at the sample
// rate the caller asks for (LucidType uses 48 kHz, like Windows). The VAD,
// chunking and WAV writing stay in the shared root code.
//
// Under the hood it uses miniaudio (github.com/gen2brain/malgo) on Apple's
// CoreAudio. miniaudio converts from whatever the mic really produces
// (often 48 kHz stereo float) to our format, the job WASAPI's
// AUTOCONVERTPCM flag does on Windows.
//
// # The Microphone permission
//
// macOS won't let an app hear the mic until the user allows it under
// System Settings > Privacy & Security > Microphone. Worse, an app that
// isn't allowed doesn't get an error: it gets SILENCE. LucidType would then
// show its "not hearing anything" notice, which is the wrong advice. So
// Open refuses with ErrMicNotAuthorized unless permission is granted; call
// RequestMicAccess at a sensible moment (first run) to show the prompt,
// and OpenMicrophoneSettings if the user said no before.
//
// The app bundle's Info.plist MUST contain NSMicrophoneUsageDescription
// (the sentence shown in the prompt). Without it macOS kills the app the
// moment it asks.
package audio

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/gen2brain/malgo"
)

// Device is one microphone.
type Device struct {
	// ID is CoreAudio's device UID, e.g. "BuiltInMicrophoneDevice". It's
	// stable across reboots and replugging, so it's what config.json's
	// mic_device_id stores. (Name can change, e.g. with a language switch.)
	ID string
	// Name is what the user sees, e.g. "MacBook Pro Microphone".
	Name string
	// IsDefault marks the mic currently chosen in System Settings > Sound.
	IsDefault bool
}

// One miniaudio context for the whole app. It's the handle miniaudio uses
// to talk to CoreAudio; creating it is slowish, so we make it once, lazily.
var (
	ctxOnce sync.Once
	ctx     *malgo.AllocatedContext
	ctxErr  error
)

func audioContext() (*malgo.AllocatedContext, error) {
	ctxOnce.Do(func() {
		ctx, ctxErr = malgo.InitContext([]malgo.Backend{malgo.BackendCoreaudio}, malgo.ContextConfig{}, nil)
		if ctxErr != nil {
			ctxErr = fmt.Errorf("audio: CoreAudio init: %w", ctxErr)
		}
	})
	return ctx, ctxErr
}

// uidFromID turns miniaudio's device ID into the CoreAudio UID string.
// On CoreAudio, miniaudio's ID is the UID as a NUL-terminated C string.
func uidFromID(id malgo.DeviceID) string {
	b := id[:]
	if i := strings.IndexByte(string(b), 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

// idFromUID is the reverse, for opening a device by its stored UID.
func idFromUID(uid string) (malgo.DeviceID, error) {
	var id malgo.DeviceID
	if len(uid) >= len(id) {
		return id, fmt.Errorf("audio: device ID too long (%d bytes)", len(uid))
	}
	copy(id[:], uid)
	return id, nil
}

// ListDevices returns every microphone (input device) macOS knows about.
func ListDevices() ([]Device, error) {
	c, err := audioContext()
	if err != nil {
		return nil, err
	}
	infos, err := c.Devices(malgo.Capture)
	if err != nil {
		return nil, fmt.Errorf("audio: listing microphones: %w", err)
	}
	out := make([]Device, 0, len(infos))
	for _, in := range infos {
		out = append(out, Device{ID: uidFromID(in.ID), Name: in.Name(), IsDefault: in.IsDefault != 0})
	}
	return out, nil
}

// ErrNoDevice means the Mac has no microphone at all (a Mac mini with
// nothing plugged in, for example).
var ErrNoDevice = errors.New("audio: no microphone found")

// DefaultDevice returns the mic chosen in System Settings > Sound > Input.
func DefaultDevice() (Device, error) {
	devs, err := ListDevices()
	if err != nil {
		return Device{}, err
	}
	for _, d := range devs {
		if d.IsDefault {
			return d, nil
		}
	}
	if len(devs) > 0 {
		return devs[0], nil // no device flagged default: take the first
	}
	return Device{}, ErrNoDevice
}
