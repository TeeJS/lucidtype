//go:build windows

// recorder_windows.go: WASAPI microphone capture. The VAD chunking it feeds
// is shared (the chunker in recorder.go).
//
// This file is dense with Windows-specific concepts. Quick glossary:
//
//   COM           - Component Object Model. Windows' object-IPC system. Every
//                   Win32 audio call goes through it. Each thread that wants
//                   to call COM functions must first "enter an apartment" via
//                   CoInitializeEx; that's what runtime.LockOSThread is for.
//
//   WASAPI        - Windows Audio Session API. The modern (Vista+) audio API.
//
//   IMMDevice     - Represents a physical audio device. We get one by asking
//                   IMMDeviceEnumerator for the default eCapture device.
//
//   IAudioClient  - The stream object. Initialize() with a format we want,
//                   Start() to begin capture, Stop() to end.
//
//   IAudioCaptureClient - The buffer pump. We poll GetNextPacketSize and
//                   GetBuffer to pull out chunks of recorded PCM.
//
// Strategy: ask WASAPI to deliver 48 kHz mono 16-bit PCM. With
// AUTOCONVERTPCM, the audio engine resamples from the device's native
// format. We slice each WASAPI packet into 20 ms VAD frames, feed each
// frame to the detector, and watch for "speech then sustained silence"
// transitions — that's a chunk boundary.

package main

import (
	"fmt"
	"log"
	"time"
	"unsafe"

	ole "github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
)

// AUDCLNT_BUFFERFLAGS_SILENT (defined by WASAPI; not exposed by go-wca).
const audClntBufferFlagsSilent uint32 = 0x2

// captureLoop initializes WASAPI, then spins in a poll loop handing each
// audio packet to the chunker (recorder.go), which slices it into 20 ms VAD
// frames and emits chunks at boundaries.
// Returns the full concatenated PCM and any error.
func (r *ChunkedRecorder) captureLoop() ([]byte, error) {
	// 1. Enter a COM apartment.
	if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err != nil {
		if oerr, ok := err.(*ole.OleError); !ok || oerr.Code() != 1 {
			return nil, fmt.Errorf("CoInitializeEx: %w", err)
		}
	}
	defer ole.CoUninitialize()

	// 2. Device enumerator.
	var deviceEnumerator *wca.IMMDeviceEnumerator
	if err := wca.CoCreateInstance(
		wca.CLSID_MMDeviceEnumerator,
		0,
		wca.CLSCTX_ALL,
		wca.IID_IMMDeviceEnumerator,
		&deviceEnumerator,
	); err != nil {
		return nil, fmt.Errorf("CoCreateInstance(MMDeviceEnumerator): %w", err)
	}
	defer deviceEnumerator.Release()

	// 3. Capture device: the user's configured mic (config.MicDeviceID) if
	//    set, otherwise the Windows default capture device. acquireCaptureDevice
	//    falls back to the default if a configured device has gone missing
	//    (unplugged USB mic, disabled, renamed).
	cfg := currentConfig()
	device, mic, err := acquireCaptureDevice(deviceEnumerator, cfg.MicDeviceID, cfg.MicDeviceName)
	if err != nil {
		r.onceArmed(func() {
			showTrayNotice("Microphone didn't open", "LucidType couldn't open a microphone: "+err.Error(), true)
		})
		return nil, err
	}
	defer device.Release()
	r.onceArmed(func() {
		log.Printf("mic: recording from %q (matched by %s)", mic.Name, mic.MatchedBy)
		if mic.Missing {
			go noticeThenSettings("Microphone not found",
				fmt.Sprintf("Couldn't find %q, so LucidType is listening on %q instead. Settings opens when you stop, so you can pick your mic.", mic.Wanted, mic.Name), false, "Audio")
		}
	})

	// 3a. If the user opted to manage the input level, set it before capturing
	//     so the recording level is consistent regardless of what other apps
	//     did to the Windows mic volume. Best-effort: a failure just leaves the
	//     level as-is and we carry on.
	// On a press, not when a standby stream opens: LucidType shouldn't move
	// the system level while nobody is dictating.
	r.onceArmed(func() {
		// Read now: a standby stream may be older than the last Save.
		cfg := currentConfig()
		if !cfg.MicVolumeManage {
			return
		}
		if err := setDeviceVolume(device, cfg.MicVolume); err != nil {
			log.Printf("mic: could not set input level to %d%%: %v", cfg.MicVolume, err)
		} else {
			log.Printf("mic: set input level to %d%%", cfg.MicVolume)
		}
	})

	// 4. Activate IAudioClient.
	var audioClient *wca.IAudioClient
	if err := device.Activate(wca.IID_IAudioClient, wca.CLSCTX_ALL, nil, &audioClient); err != nil {
		return nil, fmt.Errorf("device.Activate(IAudioClient): %w", err)
	}
	defer audioClient.Release()

	// 5. Requested format: 48 kHz mono 16-bit PCM.
	blockAlign := captureChannels * captureBitsPerSample / 8
	wfx := &wca.WAVEFORMATEX{
		WFormatTag:      wca.WAVE_FORMAT_PCM,
		NChannels:       captureChannels,
		NSamplesPerSec:  captureSampleRate,
		NAvgBytesPerSec: captureSampleRate * uint32(blockAlign),
		NBlockAlign:     blockAlign,
		WBitsPerSample:  captureBitsPerSample,
	}

	// 6. Initialize with AUTOCONVERTPCM + SRC_DEFAULT_QUALITY.
	flags := uint32(wca.AUDCLNT_STREAMFLAGS_AUTOCONVERTPCM | wca.AUDCLNT_STREAMFLAGS_SRC_DEFAULT_QUALITY)
	const bufferDuration100ns = wca.REFERENCE_TIME(10_000_000) // 1 second
	if err := audioClient.Initialize(
		wca.AUDCLNT_SHAREMODE_SHARED,
		flags,
		bufferDuration100ns,
		0,
		wfx,
		nil,
	); err != nil {
		return nil, fmt.Errorf("audioClient.Initialize: %w", err)
	}

	// 7. IAudioCaptureClient.
	var captureClient *wca.IAudioCaptureClient
	if err := audioClient.GetService(wca.IID_IAudioCaptureClient, &captureClient); err != nil {
		return nil, fmt.Errorf("audioClient.GetService: %w", err)
	}
	defer captureClient.Release()

	// 8. Polling cadence.
	var defaultPeriod, minPeriod wca.REFERENCE_TIME
	_ = audioClient.GetDevicePeriod(&defaultPeriod, &minPeriod)
	pollInterval := time.Duration(defaultPeriod) * 100
	if pollInterval <= 0 || pollInterval > 50*time.Millisecond {
		pollInterval = 10 * time.Millisecond
	}
	pollInterval /= 2

	// 9. Go.
	if err := audioClient.Start(); err != nil {
		return nil, fmt.Errorf("audioClient.Start: %w", err)
	}
	defer audioClient.Stop()

	// 10. Chunking state machine (shared; see chunker in recorder.go).
	c := newChunker(r, mic.Name)
	defer c.logStats()

	drain := func() error {
		for {
			var packetFrames uint32
			if err := captureClient.GetNextPacketSize(&packetFrames); err != nil {
				return fmt.Errorf("GetNextPacketSize: %w", err)
			}
			if packetFrames == 0 {
				break
			}
			var dataPtr *byte
			var framesRead, packetFlags uint32
			if err := captureClient.GetBuffer(&dataPtr, &framesRead, &packetFlags, nil, nil); err != nil {
				return fmt.Errorf("GetBuffer: %w", err)
			}
			if framesRead > 0 {
				sizeBytes := int(framesRead) * int(wfx.NBlockAlign)
				if packetFlags&audClntBufferFlagsSilent != 0 {
					c.write(make([]byte, sizeBytes))
				} else {
					c.write(unsafe.Slice(dataPtr, sizeBytes))
				}
			}
			if err := captureClient.ReleaseBuffer(framesRead); err != nil {
				return fmt.Errorf("ReleaseBuffer: %w", err)
			}
		}
		// Slice 20 ms frames out of pending and feed VAD.
		c.process()
		return nil
	}

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-r.stopCh:
			// Final drain so we don't lose audio captured between the
			// last tick and the stop signal.
			if err := drain(); err != nil {
				return c.full(), err
			}
			// Anything still in chunkBuf is the user's final phrase —
			// emit it as the last chunk regardless of whether silence
			// was detected (they released the hotkey, that's the
			// definitive boundary).
			c.finish()
			return c.full(), nil

		case <-ticker.C:
			if err := drain(); err != nil {
				return c.full(), err
			}
		}
	}
}
