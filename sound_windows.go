// sound_windows.go: mute the PC's sound while recording, and put it back.
//
// Only a mute LucidType made is ever undone: if the sound was already muted
// when a recording started, it stays muted afterwards.
package main

import (
	"errors"
	"fmt"
	"log"
	"runtime"
	"sync"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
)

const canMuteSound = true

var (
	soundMu sync.Mutex
	// mutedDevice is the ID of the output LucidType muted; "" = none.
	mutedDevice string
)

// muteSound mutes the default output, unless it is muted already.
func muteSound() {
	soundMu.Lock()
	defer soundMu.Unlock()
	if mutedDevice != "" {
		return
	}
	err := withOutputs(func(mmde *wca.IMMDeviceEnumerator) error {
		var device *wca.IMMDevice
		if err := mmde.GetDefaultAudioEndpoint(uint32(wca.ERender), 0, &device); err != nil {
			return fmt.Errorf("GetDefaultAudioEndpoint(eRender): %w", err)
		}
		defer device.Release()
		var id string
		if err := device.GetId(&id); err != nil {
			return err
		}
		return withVolume(device, func(aev *wca.IAudioEndpointVolume) error {
			// Windows writes a 4-byte BOOL here, so the library's *bool is
			// pointed at 4 bytes of our own.
			var muted uint32
			if err := aev.GetMute((*bool)(unsafe.Pointer(&muted))); err != nil {
				return err
			}
			if muted != 0 {
				return nil
			}
			if err := aev.SetMute(true, nil); err != nil {
				return err
			}
			mutedDevice = id
			return nil
		})
	})
	if err != nil {
		log.Printf("sound: couldn't mute: %v", err)
	}
}

// unmuteSound undoes muteSound. It does nothing if LucidType muted nothing.
func unmuteSound() {
	soundMu.Lock()
	defer soundMu.Unlock()
	if mutedDevice == "" {
		return
	}
	id := mutedDevice
	mutedDevice = ""
	err := withOutputs(func(mmde *wca.IMMDeviceEnumerator) error {
		var collection *wca.IMMDeviceCollection
		if err := mmde.EnumAudioEndpoints(uint32(wca.ERender), wca.DEVICE_STATE_ACTIVE, &collection); err != nil {
			return err
		}
		defer collection.Release()
		var count uint32
		if err := collection.GetCount(&count); err != nil {
			return err
		}
		for i := uint32(0); i < count; i++ {
			var device *wca.IMMDevice
			if err := collection.Item(i, &device); err != nil {
				continue
			}
			var got string
			device.GetId(&got)
			if got != id {
				device.Release()
				continue
			}
			defer device.Release()
			return withVolume(device, func(aev *wca.IAudioEndpointVolume) error {
				return aev.SetMute(false, nil)
			})
		}
		return errors.New("the output that was muted is gone")
	})
	if err != nil {
		log.Printf("sound: couldn't unmute: %v", err)
	}
}

func withVolume(device *wca.IMMDevice, fn func(*wca.IAudioEndpointVolume) error) error {
	var aev *wca.IAudioEndpointVolume
	if err := device.Activate(wca.IID_IAudioEndpointVolume, wca.CLSCTX_ALL, nil, &aev); err != nil {
		return fmt.Errorf("Activate(IAudioEndpointVolume): %w", err)
	}
	defer aev.Release()
	return fn(aev)
}

// withOutputs runs fn with a device enumerator, on its own COM thread (as
// withEndpointVolume does for the microphone).
func withOutputs(fn func(*wca.IMMDeviceEnumerator) error) error {
	ch := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err != nil {
			if oerr, ok := err.(*ole.OleError); !ok || oerr.Code() != 1 {
				ch <- fmt.Errorf("CoInitializeEx: %w", err)
				return
			}
		}
		defer ole.CoUninitialize()
		var mmde *wca.IMMDeviceEnumerator
		if err := wca.CoCreateInstance(
			wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL,
			wca.IID_IMMDeviceEnumerator, &mmde,
		); err != nil {
			ch <- fmt.Errorf("CoCreateInstance(MMDeviceEnumerator): %w", err)
			return
		}
		defer mmde.Release()
		ch <- fn(mmde)
	}()
	return <-ch
}
