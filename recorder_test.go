package main

import (
	"encoding/binary"
	"math"
	"testing"
)

// pcmFrames returns n 20 ms frames of a 300 Hz tone at the given amplitude
// (0 = digital silence), as 48 kHz mono 16-bit little-endian PCM.
func pcmFrames(n int, amplitude float64) []byte {
	samples := n * FrameBytes() / 2
	out := make([]byte, samples*2)
	for i := 0; i < samples; i++ {
		v := amplitude * math.Sin(2*math.Pi*300*float64(i)/float64(captureSampleRate))
		binary.LittleEndian.PutUint16(out[i*2:], uint16(int16(v)))
	}
	return out
}

// TestChunkerCutsAtPause feeds the shared chunker what any OS's capture loop
// would: a quiet start (VAD calibration), speech, a pause long enough to cut,
// then a short final phrase cut by the hotkey release.
func TestChunkerCutsAtPause(t *testing.T) {
	r := &ChunkedRecorder{silenceFrames: 10, chunks: make(chan Chunk, 16)}
	c := newChunker(r, "test mic")

	// Feed in uneven pieces, as a real audio driver does, to check that
	// framing doesn't depend on how the bytes arrive.
	feed := func(b []byte) {
		for len(b) > 0 {
			n := min(len(b), 1234)
			c.write(b[:n])
			c.process()
			b = b[n:]
		}
	}
	feed(pcmFrames(15, 0))    // calibration + quiet (pre-roll)
	feed(pcmFrames(30, 8000)) // 600 ms of speech
	feed(pcmFrames(12, 0))    // pause ≥ silenceFrames → boundary
	feed(pcmFrames(5, 8000))  // 100 ms final phrase, no pause after
	c.finish()
	close(r.chunks)

	var got []Chunk
	for ch := range r.chunks {
		got = append(got, ch)
	}
	if len(got) != 2 {
		t.Fatalf("got %d chunks, want 2 (one at the pause, one at release)", len(got))
	}
	if got[0].Seq != 0 || got[1].Seq != 1 {
		t.Errorf("sequence numbers = %d, %d; want 0, 1", got[0].Seq, got[1].Seq)
	}
	fb := FrameBytes()
	// Chunk 1: up to 12 pre-roll frames + 30 speech + 10 trailing silence.
	if n := len(got[0].PCM) / fb; n < 40 || n > 52 {
		t.Errorf("first chunk is %d frames, want 40–52", n)
	}
	if n := len(got[1].PCM) / fb; n < 5 {
		t.Errorf("final chunk is %d frames, want at least the 5 spoken", n)
	}
	if want := (15 + 30 + 12 + 5) * fb; len(c.full()) != want {
		t.Errorf("full recording is %d bytes, want %d", len(c.full()), want)
	}
}

// handsFreeTestRecorder is a hands-free recorder with the limits shrunk so
// the tests stay small: a normal pause is 10 frames; once a piece is 40
// frames, 3 frames of pause end it; at 60 frames it's cut regardless.
func handsFreeTestRecorder() *ChunkedRecorder {
	return &ChunkedRecorder{
		silenceFrames:      10,
		longPieceFrames:    40,
		shortSilenceFrames: 3,
		maxPieceFrames:     60,
		chunks:             make(chan Chunk, 16),
	}
}

func collectChunks(r *ChunkedRecorder) []Chunk {
	close(r.chunks)
	var got []Chunk
	for ch := range r.chunks {
		got = append(got, ch)
	}
	return got
}

// TestChunkerHandsFreeHardCut: talking without a pause never produces a
// piece longer than the limit (the speech server would drop the rest),
// and no audio is lost across the cut.
func TestChunkerHandsFreeHardCut(t *testing.T) {
	r := handsFreeTestRecorder()
	c := newChunker(r, "test mic")
	for _, b := range [][]byte{pcmFrames(15, 0), pcmFrames(100, 8000)} {
		c.write(b)
		c.process()
	}
	c.finish()
	got := collectChunks(r)

	fb := FrameBytes()
	if len(got) != 2 {
		t.Fatalf("got %d chunks, want 2 (one cut at the limit, one at release)", len(got))
	}
	if n := len(got[0].PCM) / fb; n != 60 {
		t.Errorf("first piece is %d frames, want exactly the 60-frame limit", n)
	}
	// 12 pre-roll frames + all 100 speech frames, split across the two.
	if n := (len(got[0].PCM) + len(got[1].PCM)) / fb; n != 112 {
		t.Errorf("pieces hold %d frames in total, want 112 (nothing lost)", n)
	}
}

// TestChunkerHandsFreePauses: a short pause doesn't end a short piece (that
// is what keeps sentences whole), but once the piece is long, the same
// short pause does, before the hard limit is reached.
func TestChunkerHandsFreePauses(t *testing.T) {
	r := handsFreeTestRecorder()
	c := newChunker(r, "test mic")
	for _, b := range [][]byte{
		pcmFrames(15, 0),    // calibration + pre-roll
		pcmFrames(20, 8000), // speech: piece = 12 + 20 = 32 frames
		pcmFrames(4, 0),     // short pause in a short piece: no cut
		pcmFrames(20, 8000), // piece = 56 frames, past the 40 mark
		pcmFrames(4, 0),     // short pause in a long piece: cut after 3
	} {
		c.write(b)
		c.process()
	}
	c.finish()
	got := collectChunks(r)

	if len(got) != 1 {
		t.Fatalf("got %d chunks, want 1", len(got))
	}
	if n := len(got[0].PCM) / FrameBytes(); n != 59 {
		t.Errorf("piece is %d frames, want 59 (12 + 20 + 4 + 20 + 3)", n)
	}
}

// TestChunkerDropsClick: a lone 40 ms click followed by a pause is not sent
// (the noise gate), and nothing is left over at release.
func TestChunkerDropsClick(t *testing.T) {
	r := &ChunkedRecorder{silenceFrames: 10, chunks: make(chan Chunk, 16)}
	c := newChunker(r, "test mic")
	for _, b := range [][]byte{pcmFrames(15, 0), pcmFrames(2, 8000), pcmFrames(12, 0)} {
		c.write(b)
		c.process()
	}
	c.finish()
	close(r.chunks)
	for ch := range r.chunks {
		t.Errorf("unexpected chunk %d (%d bytes)", ch.Seq, len(ch.PCM))
	}
}
