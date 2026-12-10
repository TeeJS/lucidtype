//go:build darwin

// audiolevel_darwin.go: the Settings "test mic" level meter on macOS. Same
// job as audiolevel_windows.go: capture from one mic WITHOUT the recorder's
// chunking, and report the peak level (0–100) for the meter.
package main

import (
	"sync/atomic"
	"time"

	"github.com/TeeJS/lucidtype/internal/mac/audio"
)

// levelMonitor captures from one device and exposes its current peak level.
type levelMonitor struct {
	level atomic.Int32  // current peak as 0–100
	stop  chan struct{} // closed by Stop()
	done  chan struct{} // closed by run() on exit
}

// startLevelMonitor begins capturing from deviceID ("" = system default).
// If the mic can't be opened (or Microphone permission is off) the meter
// just stays flat, which is itself the signal that the mic isn't working.
func startLevelMonitor(deviceID string) *levelMonitor {
	m := &levelMonitor{stop: make(chan struct{}), done: make(chan struct{})}
	go m.run(deviceID)
	return m
}

// Level returns the most recent peak level, 0–100.
func (m *levelMonitor) Level() int { return int(m.level.Load()) }

// Stop ends the monitor and waits until the mic is released.
func (m *levelMonitor) Stop() {
	close(m.stop)
	<-m.done
}

func (m *levelMonitor) run(deviceID string) {
	defer close(m.done)
	if audio.MicAuthorization() != audio.Authorized {
		<-m.stop
		return
	}
	s, err := audio.Open(deviceID, int(captureSampleRate))
	if err != nil {
		<-m.stop
		return
	}
	defer s.Close()
	// Refresh the level ~20 times a second. stream.Level is the peak since
	// the last call, so a short spike still shows.
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	frames := s.Frames()
	for {
		select {
		case <-m.stop:
			return
		case <-frames:
			// Only the level matters here; keep the queue empty.
		case <-tick.C:
			m.level.Store(int32(s.Level()))
		}
	}
}
