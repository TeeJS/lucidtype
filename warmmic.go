// warmmic.go: the "warm mic". Opening a microphone takes a moment, and people
// start talking as they press the key, so the first words were lost. With the
// warm mic on, one capture stream is already running in standby, holding only
// the last warmPreRollMs of audio in memory. A press arms that stream (see
// ChunkedRecorder.arm), so the recording starts with what was said just
// before it. After a recording stops, a new standby stream is opened.
//
// The audio from before a press is never written anywhere, and the stream is
// closed while the PC is locked. Windows only for now (warmMicSupported).

package main

import (
	"log"
	"sync"
	"time"
)

const (
	// warmPreRollMs is how much audio from before the press a recording keeps.
	warmPreRollMs = 450

	warmCheckEvery   = time.Second      // lock, settings and stream health
	warmDevicesEvery = 5 * time.Second  // microphones plugged in or out
	warmStaleAfter   = 2 * time.Second  // no audio for this long = dead stream
	warmRetryAfter   = 10 * time.Second // after a stream that wouldn't stay open
)

// warmMic owns the standby stream.
type warmMicManager struct {
	mu      sync.Mutex
	standby *ChunkedRecorder
	opened  time.Time // when standby was started
	key     string    // the mic choice and device list it was opened for
	retryAt time.Time
	busy    int           // recordings in progress; no standby meanwhile
	wake    chan struct{} // a recording ended: reopen now
}

var warm = &warmMicManager{wake: make(chan struct{}, 1)}

// startWarmMic keeps a standby stream open for as long as the settings and
// the session allow. It does nothing on systems without the warm mic.
func startWarmMic() {
	if !warmMicSupported {
		return
	}
	go warm.run()
}

func (w *warmMicManager) run() {
	ticker := time.NewTicker(warmCheckEvery)
	defer ticker.Stop()
	var devices string
	var devicesAt time.Time
	closed := false // closed because it isn't wanted, e.g. the PC is locked
	for {
		cfg := currentConfig()
		// Not before setup is finished: a new user hasn't chosen a mic, or
		// this, yet.
		want := !cfg.CloseMicBetweenRecordings && !cfg.SetupPending && !sessionLocked()
		if want && time.Since(devicesAt) >= warmDevicesEvery {
			devices, devicesAt = captureFingerprint(), time.Now()
		}
		// Only these changes are logged: a new stream opens after every
		// recording, and that would fill the log.
		if want == closed {
			closed = !want
			if closed {
				log.Print("warm mic: closed (PC locked, turned off, or setup open)")
			} else {
				log.Print("warm mic: open again")
			}
		}
		w.check(want, cfg.MicDeviceID+"|"+cfg.MicDeviceName+"|"+devices)

		select {
		case <-ticker.C:
		case <-w.wake:
		}
	}
}

// check closes a standby stream that is no longer wanted or no longer works,
// and opens one when one is wanted and there is none.
func (w *warmMicManager) check(want bool, key string) {
	var old *ChunkedRecorder
	w.mu.Lock()
	if s := w.standby; s != nil {
		dead := !w.aliveLocked()
		if dead {
			w.retryAt = time.Now().Add(warmRetryAfter)
		}
		switch {
		case dead:
			log.Print("warm mic: the stream stopped delivering audio")
		case want && key != w.key:
			log.Print("warm mic: reopening, the microphones changed")
		}
		if !want || dead || key != w.key {
			old, w.standby = s, nil
		}
	}
	if want && w.standby == nil && w.busy == 0 && time.Now().After(w.retryAt) {
		// The settings here are placeholders; take fills in the real ones.
		s := newChunkedRecorder(400, nil)
		s.arm = make(chan struct{})
		w.standby, w.opened, w.key = s, time.Now(), key
		go s.run()
	}
	w.mu.Unlock()
	if old != nil {
		if _, err := old.Stop(); err != nil {
			log.Printf("warm mic: stream ended: %v", err)
		}
	}
}

// aliveLocked reports whether the standby stream is still delivering audio.
func (w *warmMicManager) aliveLocked() bool {
	select {
	case <-w.standby.doneCh:
		return false // failed to open, or the device went away
	default:
	}
	last := w.opened
	if n := w.standby.lastData.Load(); n != 0 {
		last = time.Unix(0, n)
	}
	// Round(0) drops Go's monotonic clock, so a stream that went quiet while
	// the PC slept counts as stale on wake.
	return time.Now().Round(0).Sub(last.Round(0)) < warmStaleAfter
}

// take arms the standby stream with the settings in want and returns it, or
// nil when there is none to use (the caller then opens the mic itself). Either
// way a recording has begun; release marks its end.
func (w *warmMicManager) take(want *ChunkedRecorder) *ChunkedRecorder {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.busy++
	s := w.standby
	if s == nil {
		return nil
	}
	alive := w.aliveLocked()
	w.standby = nil
	if !alive {
		go s.Stop()
		return nil
	}
	s.silenceFrames = want.silenceFrames
	s.longPieceFrames = want.longPieceFrames
	s.shortSilenceFrames = want.shortSilenceFrames
	s.maxPieceFrames = want.maxPieceFrames
	s.onLevel = want.onLevel
	s.released = w.release
	close(s.arm) // the writes above happen before the recorder thread sees this
	return s
}

// release marks the end of a recording and asks for a new standby stream.
func (w *warmMicManager) release() {
	w.mu.Lock()
	w.busy--
	w.mu.Unlock()
	select {
	case w.wake <- struct{}{}:
	default:
	}
}
