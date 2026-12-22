// recorder.go: VAD-driven chunking of microphone audio, shared by every OS.
//
// As of Phase 3 the recorder no longer waits for hotkey release before
// surfacing audio. It splits the audio into utterance-sized chunks at
// natural pause boundaries (detected by vad.go) and emits each chunk as
// it happens, so a downstream pipeline can transcribe and paste partial
// results while the user is still speaking.
//
// The microphone itself is opened per OS: captureLoop in
// recorder_windows.go (WASAPI) or recorder_darwin.go (CoreAudio). Both
// deliver 48 kHz mono 16-bit PCM and hand it to the chunker below, which
// slices it into 20 ms VAD frames and watches for "speech then sustained
// silence" transitions — that's a chunk boundary.

package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"os"
	"runtime"
	"sync/atomic"
	"time"
)

// Audio format constants. Every OS's capture loop delivers exactly this
// format (on Windows, WASAPI converts to it; on macOS, miniaudio does).
const (
	captureSampleRate    uint32 = 48000 // 48 kHz — universally supported, easy resample to 16 kHz on the server
	captureChannels      uint16 = 1     // mono — speech doesn't benefit from stereo, and it halves the payload
	captureBitsPerSample uint16 = 16    // 16-bit signed PCM — standard "studio" depth, plenty for voice
)

// releaseTail is how much longer a dictation keeps recording after the key
// that ends it, because a release often lands while the last word is still
// sounding.
const releaseTail = 200 * time.Millisecond

// Chunk is one VAD-bounded segment of audio to be transcribed. The Seq
// field lets the downstream paste queue restore order if transcribe
// finishes out of order (chunk 2 might come back from whisper faster than
// chunk 1 if the server is doing parallel processing).
type Chunk struct {
	Seq int    // 0-indexed within this recording session
	PCM []byte // 48 kHz mono 16-bit LE PCM bytes for this chunk
}

// ChunkedRecorder runs a single push-to-talk recording session that emits
// VAD-bounded chunks as the user pauses speaking. Create with
// StartChunkedRecording, consume r.Chunks(), then call r.Stop() when the
// hotkey is released — it sends a final chunk (if any audio remains) and
// closes the chunks channel.
type ChunkedRecorder struct {
	silenceFrames int // number of consecutive silence frames that = a boundary

	// Hands-free only; 0 = off (see StartHandsFreeRecording). Once a piece
	// is longPieceFrames long, a shorter pause (shortSilenceFrames) is
	// enough to end it; at maxPieceFrames it is cut even mid-speech.
	longPieceFrames, shortSilenceFrames, maxPieceFrames int

	chunks chan Chunk    // VAD-detected chunk boundaries land here
	stopCh chan struct{} // closed by Stop() to signal the worker
	doneCh chan struct{} // closed by run() after final chunk + cleanup

	// fullPCM and err are set by run() before closing doneCh and read
	// only by Stop() after waiting on doneCh — no concurrent access.
	fullPCM []byte
	err     error

	// onLevel, if set, gets each audio frame's loudness (RMS) as it's
	// captured. The helper pill draws its level bar from it, so the pill
	// never opens a second microphone stream. Set before the worker starts;
	// called on the recorder's thread, so it must be quick.
	onLevel func(rms float64)

	// Standby (the warm mic, warmmic.go); all unused on an ordinary
	// recorder. arm is non-nil when the recorder was started in standby: it
	// keeps only the last warmPreRollMs of audio until the channel is
	// closed. The settings above are filled in before the close, which is
	// what makes them safe to read on the recorder's thread.
	arm      chan struct{}
	deferred []func()     // onceArmed work waiting for the arm; recorder thread only
	lastData atomic.Int64 // when the last frame arrived (UnixNano), to spot a dead stream
	released func()       // called once by Stop, so the next standby can open
}

// isArmed reports whether this recorder is recording for the user: always
// true for an ordinary one.
func (r *ChunkedRecorder) isArmed() bool {
	if r.arm == nil {
		return true
	}
	select {
	case <-r.arm:
		return true
	default:
		return false
	}
}

// onceArmed runs f now, or when the standby recorder is armed. Capture loops
// use it for everything the user should only see or feel on a real press:
// notices, the input level, the "recording from" log line. Call it from the
// recorder's own thread.
func (r *ChunkedRecorder) onceArmed(f func()) {
	if r.isArmed() {
		f()
		return
	}
	r.deferred = append(r.deferred, f)
}

// StartChunkedRecording begins capturing and returns a recorder. The
// returned recorder is already running by the time this function returns;
// the caller should consume r.Chunks() in a goroutine, then call r.Stop()
// when ready.
//
// silenceDurationMs controls how long a pause must last (in milliseconds)
// before the recorder cuts a chunk boundary. Comes from config.
func StartChunkedRecording(silenceDurationMs int) *ChunkedRecorder {
	return startRecorder(newChunkedRecorder(silenceDurationMs, nil))
}

// startRecorder starts a recorder with the settings in want. With the warm
// mic on, the already-open standby stream takes them over, so the recording
// begins with the audio from just before the press. Otherwise the mic is
// opened now.
func startRecorder(want *ChunkedRecorder) *ChunkedRecorder {
	if r := warm.take(want); r != nil {
		return r
	}
	want.released = warm.release
	go want.run()
	return want
}

// Hands-free piece sizes. Hands-free pastes once at the end, so unlike
// Live at pauses it gains nothing from cutting at every short pause — and
// the speech model does better on whole sentences than on 1–2 s scraps
// (the logs had pieces that were a single word: "Using", "And"). So it
// waits for a longer pause. But the speech server can't take long pieces:
// Parakeet via onnx-asr handles about 20–30 s per request, so a piece is
// never allowed past handsFreeMaxPieceMs.
const (
	handsFreePauseMs     = 1000  // the pause that normally ends a piece
	handsFreeLongPieceMs = 15000 // past this, the user's usual (shorter) pause is enough
	handsFreeMaxPieceMs  = 20000 // hard cut, even mid-speech
)

// StartHandsFreeRecording is StartChunkedRecording for the hands-free
// modes: bigger pieces (above), plus a loudness callback for every
// captured frame so the recording bar can draw its level meter (see
// ChunkedRecorder.onLevel). silenceDurationMs is the user's Settings value;
// a longer one is kept as is.
func StartHandsFreeRecording(silenceDurationMs int, onLevel func(rms float64)) *ChunkedRecorder {
	r := newChunkedRecorder(max(silenceDurationMs, handsFreePauseMs), onLevel)
	r.longPieceFrames = handsFreeLongPieceMs / vadFrameMs
	r.shortSilenceFrames = max(silenceDurationMs/vadFrameMs, 1)
	r.maxPieceFrames = handsFreeMaxPieceMs / vadFrameMs
	return startRecorder(r)
}

// newChunkedRecorder builds a recorder without starting it, so the
// hands-free variant can set its extra limits before the worker reads them.
func newChunkedRecorder(silenceDurationMs int, onLevel func(rms float64)) *ChunkedRecorder {
	silenceFrames := silenceDurationMs / vadFrameMs
	if silenceFrames < 1 {
		silenceFrames = 1
	}
	r := &ChunkedRecorder{
		silenceFrames: silenceFrames,
		// 16-deep buffer = plenty for typical speech (each chunk is
		// hundreds of ms, downstream paster drains quickly).
		chunks:  make(chan Chunk, 16),
		stopCh:  make(chan struct{}),
		doneCh:  make(chan struct{}),
		onLevel: onLevel,
	}
	return r
}

// Chunks returns the channel on which boundary-detected chunks arrive.
// The channel is closed after Stop() returns (well, after the worker
// finishes final cleanup).
func (r *ChunkedRecorder) Chunks() <-chan Chunk {
	return r.chunks
}

// Stop signals the recorder to wrap up and blocks until the worker has
// emitted any final pending audio as the last chunk and closed the
// chunks channel. Returns the full concatenated PCM (useful for writing
// test.wav for debug) and the first capture error encountered (nil on
// clean shutdown).
func (r *ChunkedRecorder) Stop() ([]byte, error) {
	close(r.stopCh)
	<-r.doneCh
	if r.released != nil {
		r.released()
	}
	return r.fullPCM, r.err
}

// run is the worker goroutine entry point. We LockOSThread so all COM
// calls (Windows) stay within the same apartment; harmless elsewhere. We close r.chunks and r.doneCh
// on exit so consumers can detect the end.
func (r *ChunkedRecorder) run() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(r.doneCh)
	defer close(r.chunks)

	r.fullPCM, r.err = r.captureLoop()
}

// chunker is the chunking state machine: each OS's captureLoop feeds it raw
// PCM (write), asks it to cut 20 ms frames (process), and at the end calls
// finish for the final phrase. Everything here is OS-neutral.
type chunker struct {
	r       *ChunkedRecorder
	micName string

	pending  bytes.Buffer // raw captured bytes not yet diced into 20 ms frames
	chunkBuf bytes.Buffer // current chunk-in-progress, shipped at next silence
	fullBuf  bytes.Buffer // everything (for test.wav)

	vad        *VAD
	frameBytes int

	// preRoll is a small ring buffer of the most recent frames of
	// pre-speech audio. When VAD first detects speech in a chunk, we
	// prepend the ring's contents to chunkBuf so we don't miss the first
	// phoneme or two — by the time the energy detector decides "yes that's
	// speech," the user has usually already vocalized 20–80 ms of audio
	// we'd otherwise drop on the floor.
	preRoll *frameRing

	// inSpeech: have we observed at least one speech frame in this chunk?
	// Used to gate silence-counting and pre-roll prepending.
	inSpeech bool
	// silenceFramesSeen: consecutive silence frames since last speech.
	// Boundary fires when this reaches r.silenceFrames.
	silenceFramesSeen int
	// voicedFrames counts the 20 ms frames in the current chunk that the
	// VAD called speech. The noise gate (keepChunk) uses it: a chunk with
	// almost no actual voice is a click, knock or cough, and speech models
	// invent a stock phrase for it. Counting voiced frames — not the
	// chunk's length — matters because every chunk also carries trailing
	// silence, so a lone click would otherwise look long enough.
	voicedFrames int

	// Per-recording stats for the "why no text" report (ported from
	// Bedrock): how many frames we've seen, how many were voice, the
	// loudest frame, and how many chunks went to the speech server.
	totalFrames, totalVoiced, chunksSent int
	peakRMS                              float64
	hearingChecked                       bool

	seq int
	// calibLogged ensures we report the VAD's calibration result exactly
	// once per recording (the frame where it flips to calibrated).
	calibLogged bool

	// Standby only: the newest audio from before the press, and whether the
	// press has happened.
	warmRing *frameRing
	armed    bool
}

// 12 frames × 20 ms = 240 ms of pre-roll. Enough to cover the VAD
// calibration window (200 ms) plus typical detector latency without
// inflating chunks meaningfully.
const preRollFrames = 12

// After this long with no voice at all, tell the user why nothing is
// appearing instead of leaving them guessing.
const hearingCheckFrames = 8000 / vadFrameMs

func newChunker(r *ChunkedRecorder, micName string) *chunker {
	frameBytes := FrameBytes()
	return &chunker{
		r:          r,
		micName:    micName,
		vad:        NewVAD(),
		frameBytes: frameBytes,
		preRoll:    newFrameRing(preRollFrames, frameBytes),
		warmRing:   newFrameRing(warmPreRollMs/vadFrameMs, frameBytes),
		armed:      r.arm == nil,
	}
}

// armIfPressed turns a standby chunker into a recording one once its
// recorder has been armed: run the deferred work, then feed the audio from
// before the press through the normal path, oldest first.
func (c *chunker) armIfPressed() {
	if c.armed || !c.r.isArmed() {
		return
	}
	c.armed = true
	for _, f := range c.r.deferred {
		f()
	}
	c.r.deferred = nil
	var held bytes.Buffer
	c.warmRing.appendTo(&held)
	for held.Len() >= c.frameBytes {
		frame := make([]byte, c.frameBytes)
		_, _ = held.Read(frame)
		c.processFrame(frame)
	}
}

// logStats writes the end-of-recording summary line. captureLoop defers it.
func (c *chunker) logStats() {
	if !c.armed {
		return // a standby stream that was never used
	}
	log.Printf("recording stopped: %d chunk(s) sent, %d ms of voice, loudest level %.0f RMS (speech threshold %.0f) on %q",
		c.chunksSent, c.totalVoiced*vadFrameMs, c.peakRMS, c.vad.Threshold(), c.micName)
}

// full returns every byte captured so far (for test.wav).
func (c *chunker) full() []byte { return c.fullBuf.Bytes() }

// write queues raw captured PCM; process cuts it into frames.
func (c *chunker) write(b []byte) { c.pending.Write(b) }

// process slices whole 20 ms frames out of pending and feeds the VAD.
func (c *chunker) process() {
	for c.pending.Len() >= c.frameBytes {
		frame := make([]byte, c.frameBytes)
		_, _ = c.pending.Read(frame)
		c.processFrame(frame)
	}
}

func (c *chunker) emit() {
	if c.chunkBuf.Len() == 0 {
		return
	}
	if !keepChunk(c.voicedFrames, false) {
		log.Printf("chunk dropped by noise gate: only %d ms of voice", c.voicedFrames*vadFrameMs)
		c.chunkBuf.Reset()
		c.inSpeech = false
		c.silenceFramesSeen = 0
		c.voicedFrames = 0
		return
	}
	c.voicedFrames = 0
	c.chunksSent++
	// Copy the bytes so the next chunkBuf reset doesn't clobber what
	// the consumer is reading. bytes.Buffer.Bytes() returns a slice
	// backed by the buffer's internal storage; we own that until
	// chunkBuf is mutated again.
	out := make([]byte, c.chunkBuf.Len())
	copy(out, c.chunkBuf.Bytes())
	c.r.chunks <- Chunk{Seq: c.seq, PCM: out}
	c.seq++
	c.chunkBuf.Reset()
	c.inSpeech = false
	c.silenceFramesSeen = 0
}

func (c *chunker) processFrame(frame []byte) {
	c.r.lastData.Store(time.Now().UnixNano())
	if !c.armed {
		c.armIfPressed()
		if !c.armed {
			c.warmRing.push(frame)
			return
		}
	}
	// Always append to full buffer for test.wav.
	c.fullBuf.Write(frame)

	isSpeech := c.vad.IsSpeech(frame)

	c.totalFrames++
	lvl := frameRMS(frame)
	if lvl > c.peakRMS {
		c.peakRMS = lvl
	}
	if c.r.onLevel != nil {
		c.r.onLevel(lvl)
	}
	if isSpeech {
		c.totalVoiced++
	}
	if !c.hearingChecked && c.totalFrames >= hearingCheckFrames {
		c.hearingChecked = true
		if title, text, warn := hearingNotice(c.totalVoiced, c.peakRMS, c.vad.Threshold(), c.micName); warn {
			go noticeThenSettings(title, text, false, "Audio")
		}
	}

	// Report the calibration outcome once, the moment it completes.
	// A "suspect" result means the user likely spoke during the 200 ms
	// calibration window; the threshold fell back to the safe minimum.
	if !c.calibLogged && c.vad.Calibrated() {
		c.calibLogged = true
		if c.vad.CalibrationSuspect() {
			log.Printf("VAD calibration suspect: measured noise floor %.0f RMS exceeds ceiling %.0f (likely spoke too soon); using fallback threshold %.0f",
				c.vad.NoiseFloor(), noiseFloorCeiling, c.vad.Threshold())
		} else {
			log.Printf("VAD calibrated: noise floor %.0f RMS, speech threshold %.0f",
				c.vad.NoiseFloor(), c.vad.Threshold())
		}
	}

	if isSpeech {
		if !c.inSpeech {
			// First speech frame after silence — prepend the
			// pre-roll ring buffer so we don't miss the leading
			// edge of the utterance (VAD calibration + detector
			// latency eats the first ~200 ms otherwise).
			c.preRoll.appendTo(&c.chunkBuf)
		}
		c.inSpeech = true
		c.silenceFramesSeen = 0
		c.voicedFrames++
		c.chunkBuf.Write(frame)
		c.cutIfTooLong()
		return
	}
	if c.inSpeech {
		// Trailing silence after speech: append to current chunk and
		// see if we've accumulated enough silence to cut.
		c.chunkBuf.Write(frame)
		c.silenceFramesSeen++
		need := c.r.silenceFrames
		if c.r.longPieceFrames > 0 && c.pieceFrames() >= c.r.longPieceFrames {
			// Hands-free piece getting long: take the next ordinary
			// pause rather than risk the hard cut in mid-word.
			need = c.r.shortSilenceFrames
		}
		if c.silenceFramesSeen >= need {
			c.emit()
			return
		}
		c.cutIfTooLong()
		return
	}
	// Pre-speech silence between chunks: stash in the pre-roll ring
	// so we can prepend it when speech finally arrives.
	c.preRoll.push(frame)
}

// pieceFrames is how many 20 ms frames the piece in progress holds.
func (c *chunker) pieceFrames() int { return c.chunkBuf.Len() / c.frameBytes }

// cutIfTooLong ends the piece in progress, even mid-speech, once it reaches
// the hands-free limit (maxPieceFrames; 0 = no limit). A word may be split
// across two pieces, which beats the speech server dropping the overflow.
func (c *chunker) cutIfTooLong() {
	if c.r.maxPieceFrames > 0 && c.pieceFrames() >= c.r.maxPieceFrames {
		log.Printf("piece cut at %d s without a pause (speech server limit)", c.pieceFrames()*vadFrameMs/1000)
		c.emit()
	}
}

// finish ships whatever is still in chunkBuf: the user's final phrase.
// Call it after the final drain. It's emitted regardless of whether
// silence was detected (they released the hotkey, that's the definitive
// boundary), unless the noise gate says it's not speech.
func (c *chunker) finish() {
	c.armIfPressed() // a tap: pressed and released before another frame came in
	if c.chunkBuf.Len() > 0 && !keepChunk(c.voicedFrames, true) {
		log.Printf("final chunk dropped by noise gate: only %d ms of voice", c.voicedFrames*vadFrameMs)
	} else if c.chunkBuf.Len() > 0 {
		out := make([]byte, c.chunkBuf.Len())
		copy(out, c.chunkBuf.Bytes())
		c.r.chunks <- Chunk{Seq: c.seq, PCM: out}
	}
}

// writeWAV serializes raw PCM bytes to a standard WAV file at `path`.
// Format args must match the data; we don't inspect the bytes, only
// describe them in the header.
//
// WAV / RIFF file layout (little-endian, no padding):
//
//	"RIFF" (4) + (file size - 8) (uint32) + "WAVE" (4)
//	"fmt " (4) + 16 (uint32) + format tag (uint16) + channels (uint16) +
//	   sample rate (uint32) + byte rate (uint32) + block align (uint16) +
//	   bits per sample (uint16)
//	"data" (4) + data size (uint32) + PCM samples
func writeWAV(path string, pcm []byte, sampleRate uint32, channels uint16, bitsPerSample uint16) error {
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	defer f.Close()

	byteRate := sampleRate * uint32(channels) * uint32(bitsPerSample) / 8
	blockAlign := channels * bitsPerSample / 8
	dataSize := uint32(len(pcm))
	chunkSize := 36 + dataSize

	if err := writeHeader(f, chunkSize, sampleRate, channels, bitsPerSample, byteRate, blockAlign, dataSize); err != nil {
		return fmt.Errorf("write header: %w", err)
	}
	if _, err := f.Write(pcm); err != nil {
		return fmt.Errorf("write data: %w", err)
	}
	return nil
}

// frameRing is a tiny fixed-capacity ring buffer of 20 ms PCM frames,
// used by the chunked recorder to keep recent pre-speech audio on hand.
// When VAD finally fires, we prepend the ring's contents to the current
// chunk so the first phoneme of the utterance survives the VAD's
// calibration + detection latency.
//
// All operations are O(1). The internal frames slice has fixed length =
// capacity; push wraps around via modular indexing on next.
type frameRing struct {
	frames   [][]byte // each entry is a frameBytes-sized slice
	capacity int      // max number of frames retained
	next     int      // index of the next slot to write
	filled   int      // number of slots currently populated (≤ capacity)
}

func newFrameRing(capacity, frameBytes int) *frameRing {
	return &frameRing{
		frames:   make([][]byte, capacity),
		capacity: capacity,
	}
}

// push copies frame into the ring. The frame slice is copied so the
// caller is free to reuse the underlying buffer.
func (r *frameRing) push(frame []byte) {
	cp := make([]byte, len(frame))
	copy(cp, frame)
	r.frames[r.next] = cp
	r.next = (r.next + 1) % r.capacity
	if r.filled < r.capacity {
		r.filled++
	}
}

// appendTo writes the ring's stored frames into dst in chronological
// order (oldest first), then clears the ring. We clear so each chunk's
// pre-roll comes only from audio that was actually pre-speech for THIS
// chunk — not stale frames from a previous utterance.
func (r *frameRing) appendTo(dst *bytes.Buffer) {
	// Oldest frame is at position (next - filled), modulo capacity.
	start := (r.next - r.filled + r.capacity) % r.capacity
	for i := 0; i < r.filled; i++ {
		idx := (start + i) % r.capacity
		dst.Write(r.frames[idx])
		r.frames[idx] = nil
	}
	r.next = 0
	r.filled = 0
}

func writeHeader(w io.Writer, chunkSize, sampleRate uint32, channels, bitsPerSample uint16, byteRate uint32, blockAlign uint16, dataSize uint32) error {
	le := binary.LittleEndian
	if _, err := io.WriteString(w, "RIFF"); err != nil {
		return err
	}
	if err := binary.Write(w, le, chunkSize); err != nil {
		return err
	}
	if _, err := io.WriteString(w, "WAVE"); err != nil {
		return err
	}
	if _, err := io.WriteString(w, "fmt "); err != nil {
		return err
	}
	if err := binary.Write(w, le, uint32(16)); err != nil {
		return err
	}
	if err := binary.Write(w, le, uint16(1)); err != nil {
		return err
	}
	if err := binary.Write(w, le, channels); err != nil {
		return err
	}
	if err := binary.Write(w, le, sampleRate); err != nil {
		return err
	}
	if err := binary.Write(w, le, byteRate); err != nil {
		return err
	}
	if err := binary.Write(w, le, blockAlign); err != nil {
		return err
	}
	if err := binary.Write(w, le, bitsPerSample); err != nil {
		return err
	}
	if _, err := io.WriteString(w, "data"); err != nil {
		return err
	}
	if err := binary.Write(w, le, dataSize); err != nil {
		return err
	}
	return nil
}
