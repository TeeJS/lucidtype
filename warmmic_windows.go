//go:build windows

// warmmic_windows.go: what the warm mic (warmmic.go) needs from Windows:
// whether the session is locked, and whether the microphones have changed.

package main

import (
	"runtime"
	"strings"
	"unsafe"

	ole "github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
	"golang.org/x/sys/windows"
)

const warmMicSupported = true

var (
	wtsapi32                       = windows.NewLazySystemDLL("wtsapi32.dll")
	procWTSQuerySessionInformation = wtsapi32.NewProc("WTSQuerySessionInformationW")
	procWTSFreeMemory              = wtsapi32.NewProc("WTSFreeMemory")
)

// wtsSessionInfo is the start of Windows' WTSINFOEXW. The padding is there
// because the structure inside the union is 8-byte aligned.
type wtsSessionInfo struct {
	Level     uint32
	_         uint32
	SessionID uint32
	State     uint32
	Flags     int32 // 0 = locked, 1 = unlocked, -1 = unknown
}

// sessionLocked reports whether this user's session is locked. It only asks
// Windows a question; nothing is hooked. If Windows won't say, it answers no.
func sessionLocked() bool {
	const (
		currentSession   = 0xFFFFFFFF // WTS_CURRENT_SESSION
		wtsSessionInfoEx = 25         // WTS_INFO_CLASS WTSSessionInfoEx
		stateLocked      = 0          // WTS_SESSIONSTATE_LOCK
	)
	var info *wtsSessionInfo
	var size uint32
	ok, _, _ := procWTSQuerySessionInformation.Call(0, currentSession, wtsSessionInfoEx,
		uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&size)))
	if ok == 0 || info == nil {
		return false
	}
	defer procWTSFreeMemory.Call(uintptr(unsafe.Pointer(info)))
	return size >= uint32(unsafe.Sizeof(*info)) && info.Level == 1 && info.Flags == stateLocked
}

// captureFingerprint changes when a microphone is plugged in or out, or the
// default one changes, so the standby stream can move to the right device.
func captureFingerprint() string {
	var ids []string
	if devs, err := listCaptureDevices(); err == nil {
		for _, d := range devs {
			ids = append(ids, d.ID)
		}
	}
	return defaultCaptureID() + "|" + strings.Join(ids, ",")
}

// defaultCaptureID is the ID of Windows' default microphone, or "". COM runs
// on its own locked thread, as in listCaptureDevices.
func defaultCaptureID() string {
	ch := make(chan string, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		var id string
		defer func() { ch <- id }()

		if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err != nil {
			if oerr, ok := err.(*ole.OleError); !ok || oerr.Code() != 1 {
				return
			}
		}
		defer ole.CoUninitialize()

		var mmde *wca.IMMDeviceEnumerator
		if err := wca.CoCreateInstance(
			wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL,
			wca.IID_IMMDeviceEnumerator, &mmde,
		); err != nil {
			return
		}
		defer mmde.Release()

		var dev *wca.IMMDevice
		if err := mmde.GetDefaultAudioEndpoint(uint32(wca.ECapture), 0, &dev); err != nil {
			return
		}
		defer dev.Release()
		dev.GetId(&id)
	}()
	return <-ch
}
