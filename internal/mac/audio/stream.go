//go:build darwin || linux

package audio

import (
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/gen2brain/malgo"
)

// frameQueue is how many 20 ms frames may wait for the reader before we
// start dropping: 500 frames = 10 seconds. The reader (the recorder's VAD
// loop) normally keeps up easily; this only matters if it stalls.
const frameQueue = 500

// Stream is an open microphone delivering 20 ms PCM frames.
type Stream struct {
	dev        *malgo.Device
	frames     chan []byte
	level      atomic.Int32
	dropped    atomic.Int64
	sampleRate int
	device     Device

	closeOnce sync.Once
	mu        sync.Mutex // guards closed vs. the audio callback's send
	closed    bool
}

// Open starts capturing from the mic with the given ID ("" = the default
// mic) and delivers mono signed 16-bit little-endian PCM at sampleRate
// (LucidType passes 48000), in frames of exactly FrameMs.
//
// It refuses with ErrMicNotAuthorized unless the Microphone permission is
// granted (see the package doc: unauthorized capture is silent, not an
// error, so we check first). If the requested ID isn't found, the caller
// should fall back to "" (default), as the Windows recorder does.
func Open(deviceID string, sampleRate int) (*Stream, error) {
	if st := MicAuthorization(); st != Authorized {
		return nil, fmt.Errorf("%w (status: %s)", ErrMicNotAuthorized, st)
	}
	c, err := audioContext()
	if err != nil {
		return nil, err
	}

	chosen, err := resolveDevice(deviceID)
	if err != nil {
		return nil, err
	}

	cfg := malgo.DefaultDeviceConfig(malgo.Capture)
	cfg.Capture.Format = malgo.FormatS16
	cfg.Capture.Channels = 1
	cfg.SampleRate = uint32(sampleRate)
	cfg.PeriodSizeInMilliseconds = FrameMs // ask the driver for ~20 ms buffers

	// miniaudio wants the device ID as a pointer it can read during init.
	// We hand it a pointer to our own copy, which stays alive until
	// InitDevice returns (it copies what it needs).
	var id malgo.DeviceID
	if chosen.ID != "" {
		if id, err = idFromUID(chosen.ID); err != nil {
			return nil, err
		}
		cfg.Capture.DeviceID = id.Pointer() // C copy; freed below
	}

	s := &Stream{
		frames:     make(chan []byte, frameQueue),
		sampleRate: sampleRate,
		device:     chosen,
	}
	fr := newFramer(FrameBytes(sampleRate))

	// onData runs on CoreAudio's real-time audio thread for every buffer.
	// It must never block, so a full queue drops the frame (and counts it)
	// rather than wait.
	onData := func(_, input []byte, _ uint32) {
		fr.push(input, func(frame []byte) {
			raisePeak(&s.level, int32(peakLevel(frame)))
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.closed {
				return
			}
			select {
			case s.frames <- frame:
			default:
				s.dropped.Add(1)
			}
		})
	}

	dev, err := malgo.InitDevice(c.Context, cfg, malgo.DeviceCallbacks{Data: onData})
	freeDeviceIDPointer(cfg.Capture.DeviceID)
	if err != nil {
		return nil, fmt.Errorf("audio: opening %q: %w", chosen.Name, err)
	}
	if err := dev.Start(); err != nil {
		dev.Uninit()
		return nil, fmt.Errorf("audio: starting %q: %w", chosen.Name, err)
	}
	s.dev = dev
	return s, nil
}

// resolveDevice finds the Device for an ID, or the default for "".
func resolveDevice(deviceID string) (Device, error) {
	if deviceID == "" {
		return DefaultDevice()
	}
	devs, err := ListDevices()
	if err != nil {
		return Device{}, err
	}
	for _, d := range devs {
		if d.ID == deviceID {
			return d, nil
		}
	}
	return Device{}, fmt.Errorf("%w: %q", ErrDeviceNotFound, deviceID)
}

// Frames delivers the captured audio, one 20 ms frame per receive. The
// channel closes after Close.
func (s *Stream) Frames() <-chan []byte { return s.frames }

// Level is the loudest moment since the previous Level call, 0–100, for
// the Settings meter. "Since the previous call" (peak-hold) matches the
// Windows meter, which takes the max over everything captured between
// polls; just reporting the latest 20 ms frame would miss short peaks.
// Reading resets it, so only one reader (the meter) should call it.
func (s *Stream) Level() int { return int(s.level.Swap(0)) }

// raisePeak sets *p to v if v is louder (lock-free: the audio thread
// writes while the meter reads).
func raisePeak(p *atomic.Int32, v int32) {
	for {
		cur := p.Load()
		if v <= cur || p.CompareAndSwap(cur, v) {
			return
		}
	}
}

// Dropped counts frames thrown away because the reader fell 10 s behind.
// Should stay 0; worth logging if it isn't.
func (s *Stream) Dropped() int64 { return s.dropped.Load() }

// Device is the microphone this stream is recording from.
func (s *Stream) Device() Device { return s.device }

// SampleRate is the rate the frames are delivered at.
func (s *Stream) SampleRate() int { return s.sampleRate }

// Close stops capture and closes the Frames channel. Safe to call twice.
func (s *Stream) Close() error {
	s.closeOnce.Do(func() {
		s.dev.Uninit() // stops the device; no more callbacks after this
		s.mu.Lock()
		s.closed = true
		close(s.frames)
		s.mu.Unlock()
	})
	return nil
}
