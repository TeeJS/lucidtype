//go:build darwin || linux

package audio

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestFrameBytes(t *testing.T) {
	cases := map[int]int{48000: 1920, 16000: 640, 44100: 1764}
	for rate, want := range cases {
		if got := FrameBytes(rate); got != want {
			t.Errorf("FrameBytes(%d) = %d, want %d", rate, got, want)
		}
	}
}

// Whatever sizes the driver hands us, the frames that come out must be
// exactly frameBytes each and, joined, equal the input byte-for-byte.
func TestFramerExactFramesNoLoss(t *testing.T) {
	const size = 1920
	var in bytes.Buffer
	for i := 0; i < 10*size+123; i++ {
		in.WriteByte(byte(i * 7))
	}
	f := newFramer(size)
	var out bytes.Buffer
	n := 0
	data := in.Bytes()
	for _, chunk := range []int{1, 511, 1024, 4096, 3, 2000, 9000} {
		if chunk > len(data) {
			chunk = len(data)
		}
		f.push(data[:chunk], func(fr []byte) {
			if len(fr) != size {
				t.Fatalf("frame of %d bytes, want %d", len(fr), size)
			}
			out.Write(fr)
			n++
		})
		data = data[chunk:]
	}
	f.push(data, func(fr []byte) { out.Write(fr); n++ })
	if n != 10 {
		t.Errorf("got %d frames, want 10", n)
	}
	if !bytes.Equal(out.Bytes(), in.Bytes()[:10*size]) {
		t.Error("frames don't rejoin to the input")
	}
	if len(f.pending) != 123 {
		t.Errorf("leftover = %d bytes, want 123", len(f.pending))
	}
}

// Frames handed out must not change when the framer is reused (the
// recorder keeps them in its pre-roll ring).
func TestFramerFramesAreIndependent(t *testing.T) {
	f := newFramer(4)
	var frames [][]byte
	keep := func(fr []byte) { frames = append(frames, fr) }
	f.push([]byte{1, 2, 3, 4, 5, 6}, keep)
	f.push([]byte{7, 8, 9, 9}, keep)
	if !bytes.Equal(frames[0], []byte{1, 2, 3, 4}) || !bytes.Equal(frames[1], []byte{5, 6, 7, 8}) {
		t.Errorf("frames changed: %v", frames)
	}
}

func pcm(samples ...int16) []byte {
	b := make([]byte, 2*len(samples))
	for i, s := range samples {
		binary.LittleEndian.PutUint16(b[2*i:], uint16(s))
	}
	return b
}

func TestPeakLevel(t *testing.T) {
	cases := []struct {
		frame []byte
		want  int
	}{
		{pcm(0, 0, 0), 0},
		{pcm(100, -32767, 5), 100},
		{pcm(-32768), 100}, // clamp
		{pcm(16384, -100), 50},
		{pcm(327), 0}, // 327*100/32767 rounds down to 0
		{nil, 0},
	}
	for _, c := range cases {
		if got := peakLevel(c.frame); got != c.want {
			t.Errorf("peakLevel(%v) = %d, want %d", c.frame, got, c.want)
		}
	}
}

// Level is peak-hold: the loudest value since the last read, then reset.
func TestRaisePeakHolds(t *testing.T) {
	var s Stream
	for _, v := range []int32{3, 40, 7, 12} {
		raisePeak(&s.level, v)
	}
	if got := s.Level(); got != 40 {
		t.Errorf("Level() = %d, want the peak 40", got)
	}
	if got := s.Level(); got != 0 {
		t.Errorf("second Level() = %d, want 0 after reset", got)
	}
}
