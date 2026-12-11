//go:build darwin || linux

package audio

// FrameMs is the length of every frame a Stream delivers: 20 ms, the VAD's
// frame size (vadFrameMs in vad.go).
const FrameMs = 20

// FrameBytes is the size of one 20 ms frame of mono signed 16-bit PCM at
// sampleRate: 48000 Hz → 960 samples → 1920 bytes.
func FrameBytes(sampleRate int) int { return sampleRate * FrameMs / 1000 * 2 }

// framer cuts the audio driver's arbitrary-sized buffers into exact
// 20 ms frames. The driver hands us whatever it has (often 512 samples, but
// it varies); the VAD needs fixed 20 ms frames. Leftover bytes wait in
// pending for the next buffer. Pure Go, so it's unit-tested.
type framer struct {
	size    int
	pending []byte
}

func newFramer(frameBytes int) *framer { return &framer{size: frameBytes} }

// push adds raw bytes and calls emit once per complete frame, in order.
// Each frame is a fresh slice the receiver may keep.
func (f *framer) push(b []byte, emit func(frame []byte)) {
	f.pending = append(f.pending, b...)
	for len(f.pending) >= f.size {
		frame := make([]byte, f.size)
		copy(frame, f.pending[:f.size])
		emit(frame)
		f.pending = f.pending[f.size:]
	}
	// Move the leftover to the front of a fresh buffer now and then, so
	// pending doesn't keep a huge backing array alive forever.
	if cap(f.pending) > 64*f.size {
		f.pending = append([]byte(nil), f.pending...)
	}
}

// peakLevel returns the loudest sample in a 16-bit little-endian PCM frame
// as 0–100, the same scale as the Windows Settings meter (audiolevel.go).
func peakLevel(frame []byte) int {
	peak := 0
	for i := 0; i+1 < len(frame); i += 2 {
		s := int(int16(uint16(frame[i]) | uint16(frame[i+1])<<8))
		if s < 0 {
			s = -s
		}
		if s > peak {
			peak = s
		}
	}
	lvl := peak * 100 / 32767
	if lvl > 100 {
		lvl = 100 // -32768 is one step louder than +32767
	}
	return lvl
}
