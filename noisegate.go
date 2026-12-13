// noisegate.go: the two filters that stop room noise from turning into text.
// Both are ported from Bedrock Panel's LucidType (claudevoice-vad.js and
// voiceConfig.js), where they were field-tested.
//
//  1. keepChunk — the audio-side gate. Runs in the recorder BEFORE a chunk
//     is sent for transcription. A chunk with too little actual voice in it
//     is a click, a knock or a cough, and speech models invent a stock
//     phrase ("Thank you.") when handed one.
//
//  2. isLikelyHallucination — the text-side filter. Runs AFTER
//     transcription. Drops a chunk whose every sentence is a known stock
//     phrase: video credits, a lone "you", filler sounds.
//
// Both are pure functions (no audio, no Win32), so they're unit-tested in
// noisegate_test.go.
package main

import (
	"regexp"
	"strings"
	"unicode"
)

// minVoicedMs is the least voice a normal chunk must carry to be sent.
// 100 ms rejects clicks and knocks (under ~60 ms voiced) but keeps a soft
// one-syllable "yes" or "no". Same value Bedrock settled on.
const minVoicedMs = 100

// minFinalVoicedMs is the gate for the LAST chunk of a recording, the one
// cut by releasing the hotkey rather than by a pause. It can be the tail of
// a word, so it gets a lower bar — but not zero, because a chunk with no
// voice at all is only noise.
const minFinalVoicedMs = 40

// keepChunk reports whether a chunk with voicedFrames 20 ms speech frames
// should be sent for transcription. final marks the release-cut last chunk.
func keepChunk(voicedFrames int, final bool) bool {
	min := minVoicedMs
	if final {
		min = minFinalVoicedMs
	}
	return voicedFrames*vadFrameMs >= min
}

// noisePhrases are the transcripts that are never real dictation. Whisper
// learned them from YouTube captions and produces them on near-silence.
//
// Deliberately NOT on the list: "thank you", "thanks", "bye", "okay",
// "no". In dictation those are real content — someone dictating an
// email can say "Thank you." (The old list dropped "thank you"; that was
// the bug this replaces.)
//
// "yeah" and "yes" ARE on the list (T.J., 2026-12-12). Parakeet produces a
// lone "Yeah." from under a second of breath or click (three times in one
// day's log), and Cleanup then turns it into "Yes." — which an AI tool
// reading the pasted text can take as approval. The cost: a piece that is
// genuinely just "yeah" or "yes" on its own, between pauses, is dropped
// too, and the user types it. A sentence that contains one ("Yes, send
// it.") is kept, as with every phrase here.
var noisePhrases = map[string]bool{
	"yeah": true, "yes": true,
	"thanks for watching": true, "thank you for watching": true,
	"thanks for listening": true, "thank you for listening": true,
	"please subscribe": true, "like and subscribe": true, "subscribe": true,
	"subtitles by the amara org community": true,
	"see you next time":                    true, "see you in the next video": true, "i'll see you next time": true,
	"you": true, "uh": true, "um": true, "hmm": true, "mm": true, "mhm": true,
	"mm hmm": true, "uh huh": true, "ah": true, "oh": true, "huh": true, "pfft": true,
}

// sentenceEnd splits on . ! ? only when followed by whitespace or the end,
// so "amara.org" stays one word.
var sentenceEnd = regexp.MustCompile(`[.!?]+(\s|$)`)

// isLikelyHallucination reports whether EVERY sentence in text is a known
// noise phrase. A real sentence that merely contains one ("Um, let's meet
// Tuesday.") is kept; only a chunk made entirely of noise is dropped.
// Matching ignores case and punctuation, and keeps every script's letters,
// so non-English speech never normalizes down to an English phrase.
func isLikelyHallucination(text string) bool {
	text = strings.ToLower(strings.ReplaceAll(text, "’", "'"))
	parts := sentenceEnd.Split(text, -1)
	seen := 0
	for _, p := range parts {
		p = normalizePhrase(p)
		if p == "" {
			continue
		}
		seen++
		if !noisePhrases[p] {
			return false
		}
	}
	return seen > 0
}

// normalizePhrase turns everything but letters, digits and apostrophes into
// spaces, then collapses runs of spaces.
func normalizePhrase(s string) string {
	mapped := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' {
			return r
		}
		return ' '
	}, s)
	return strings.Join(strings.Fields(mapped), " ")
}

// hearingNotice decides, 8 seconds into a recording, whether to tell the
// user why nothing is being typed. Ported from Bedrock's hearing check.
//   - Some voice was heard: say nothing (warn = false).
//   - The mic is almost dead (peak under a quarter of the speech
//     threshold): it's muted, unplugged, or the wrong mic.
//   - Sound is there but never loud enough to count as speech: the mic is
//     too quiet or too far away.
func hearingNotice(voicedFrames int, peakRMS, threshold float64, micName string) (title, text string, warn bool) {
	if voicedFrames > 0 {
		return "", "", false
	}
	if micName == "" {
		micName = "the microphone"
	}
	if peakRMS < threshold/4 {
		return "Not hearing anything",
			"No sound is reaching LucidType from " + micName + ". Check it isn't muted. Settings opens when you stop, so you can check it's the right mic.", true
	}
	return "Too quiet to hear speech",
		"LucidType hears " + micName + ", but nothing loud enough to be speech. Move closer. Settings opens when you stop, so you can raise the level.", true
}
