//go:build darwin

// recorder_darwin.go: microphone capture on macOS. CoreAudio (through
// internal/mac/audio) delivers 48 kHz mono 16-bit PCM in 20 ms frames; we
// hand them to the shared chunker (recorder.go), exactly as the Windows
// WASAPI loop does.
//
// macOS records only after the user allows it (System Settings → Privacy &
// Security → Microphone). Without that, capture isn't an error, it's just
// silence, so we check first (ensureMicPermission in audiodevices_darwin.go).
package main

import (
	"errors"
	"fmt"
	"log"

	"github.com/TeeJS/lucidtype/internal/mac/audio"
)

// captureLoop opens the configured mic, then feeds every captured frame to
// the chunker until Stop. Returns the full concatenated PCM and any error.
func (r *ChunkedRecorder) captureLoop() ([]byte, error) {
	if err := ensureMicPermission(); err != nil {
		return nil, err
	}

	// Pick the mic: the user's saved one (by ID, then by name), else the
	// system default. Same fallback rules as Windows.
	cfg := currentConfig()
	mic, err := acquireCaptureDevice(cfg.MicDeviceID, cfg.MicDeviceName)
	if err != nil {
		showTrayNotice("Microphone didn't open", "LucidType couldn't open a microphone: "+err.Error(), true)
		return nil, err
	}
	log.Printf("mic: recording from %q (matched by %s)", mic.Name, mic.MatchedBy)
	if mic.Missing {
		go noticeThenSettings("Microphone not found",
			fmt.Sprintf("Couldn't find %q, so LucidType is listening on %q instead. Settings opens when you stop, so you can pick your mic.", mic.Wanted, mic.Name), false, "Audio")
	}

	// If the user opted to manage the input level, set it before capturing.
	// Best-effort, as on Windows: many USB mics have no settable level.
	if cfg.MicVolumeManage {
		if err := audio.SetInputVolume(mic.id, cfg.MicVolume); err != nil {
			log.Printf("mic: could not set input level to %d%%: %v", cfg.MicVolume, err)
		} else {
			log.Printf("mic: set input level to %d%%", cfg.MicVolume)
		}
	}

	stream, err := audio.Open(mic.id, int(captureSampleRate))
	if err != nil {
		showTrayNotice("Microphone didn't open", "LucidType couldn't open a microphone: "+err.Error(), true)
		return nil, err
	}
	defer stream.Close()

	c := newChunker(r, mic.Name)
	defer c.logStats()
	defer func() {
		if n := stream.Dropped(); n > 0 {
			log.Printf("mic: %d frame(s) dropped (the app fell behind the audio thread)", n)
		}
	}()

	frames := stream.Frames()
	for {
		select {
		case <-r.stopCh:
			// Stop the device first, then take every frame it already
			// delivered (Close closes the channel once the audio thread
			// is done), so the last words aren't lost.
			stream.Close()
			for f := range frames {
				c.write(f)
			}
			c.process()
			c.finish()
			return c.full(), nil

		case f, ok := <-frames:
			if !ok {
				return c.full(), errors.New("the microphone stopped delivering audio")
			}
			c.write(f)
			c.process()
		}
	}
}
