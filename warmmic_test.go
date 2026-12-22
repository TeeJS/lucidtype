package main

import "testing"

// A standby chunker keeps only the newest warmPreRollMs, sends nothing, and on
// the press puts that audio at the front of the recording.
func TestStandbyKeepsPreRoll(t *testing.T) {
	r := newChunkedRecorder(200, nil)
	r.arm = make(chan struct{})
	ran := false
	r.onceArmed(func() { ran = true })
	c := newChunker(r, "test mic")

	feed := func(b []byte) {
		c.write(b)
		c.process()
	}
	feed(pcmFrames(100, 0))   // two quiet seconds in standby
	feed(pcmFrames(10, 8000)) // 200 ms said just before the press
	if ran || len(c.full()) != 0 {
		t.Fatal("standby acted before the press")
	}

	close(r.arm)
	feed(pcmFrames(10, 8000))
	c.finish()

	if !ran {
		t.Error("deferred work didn't run")
	}
	fb := FrameBytes()
	if got, want := len(c.full())/fb, warmPreRollMs/vadFrameMs+10; got != want {
		t.Errorf("recorded %d frames, want %d (pre-roll plus what came after)", got, want)
	}
	select {
	case ch := <-r.chunks:
		// Both bursts of speech are in the piece.
		if n := len(ch.PCM) / fb; n < 20 {
			t.Errorf("piece is %d frames, want at least 20", n)
		}
	default:
		t.Fatal("no piece sent")
	}
}
