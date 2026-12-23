// voicerewrite.go: saying the rewrite phrase at the end of a hands-free
// dictation ("... rewrite this, more polite") sends what came before it to the
// Rewrite AI with that request.
package main

import (
	_ "embed"
	"regexp"
	"strings"
)

// defaultVoiceRewritePrompt is followed by what the user asked for. A prompt,
// so it is data and can be overridden in config.json (voice_rewrite_prompt).
//
//go:embed voice_rewrite_prompt.txt
var defaultVoiceRewritePrompt string

// voiceOption marks a transformText option that carries a spoken request.
const voiceOption = "voice:"

// defaultRewritePhrase is what the earlier on/off switch listened for.
const defaultRewritePhrase = "rewrite this"

// voiceRequestWords is the longest request taken for one; past that, the
// phrase was part of what the user was saying.
const voiceRequestWords = 20

// afterComma is what may follow the phrase after only a comma, which is weaker
// than a full stop: nothing, punctuation, or the start of a request. "Before
// Friday, rewrite this section" is not one.
var afterComma = regexp.MustCompile(`(?i)^\s*($|[,.:;!?-]|(more|less|as|to|so|in|into|shorter|longer|simpler|politely|professionally|casually|formally)\b)`)

// phraseCommand matches the phrase where it can be a command: after
// punctuation, so that "can you rewrite this" stays ordinary text. nil when
// there is no phrase.
func phraseCommand(phrase string) *regexp.Regexp {
	words := spokenWord.FindAllString(phrase, -1)
	if len(words) == 0 {
		return nil
	}
	for i, w := range words {
		words[i] = strings.ReplaceAll(strings.ReplaceAll(w, "’", "'"), "'", "['’]")
	}
	return regexp.MustCompile(`(?i)([.!?…,]["'”’)]*\s+)(` + strings.Join(words, `[\s,-]+`) + `)([^\p{L}\p{N}]|$)`)
}

// cutVoiceRewrite splits text into what to rewrite and how. ask may be empty.
func cutVoiceRewrite(text, phrase string) (body, ask string, ok bool) {
	re := phraseCommand(phrase)
	if re == nil {
		return text, "", false
	}
	all := re.FindAllStringSubmatchIndex(text, -1)
	if len(all) == 0 {
		return text, "", false
	}
	m := all[len(all)-1]
	rest := text[m[5]:]
	if strings.HasPrefix(text[m[2]:], ",") && !afterComma.MatchString(rest) {
		return text, "", false
	}
	body = strings.TrimRight(strings.TrimSpace(text[:m[4]]), ",")
	ask = strings.TrimSpace(strings.TrimLeft(rest, " ,.:;-"))
	if body == "" || len(strings.Fields(ask)) > voiceRequestWords {
		return text, "", false
	}
	return body, ask, true
}

// cutStop takes the stop phrase out of a piece and reports whether it was
// said. It normally ends the piece; it also counts just before the rewrite
// command ("that's all. Rewrite this politely"), said without a long pause.
func cutStop(text, stop, rewrite string) (string, bool) {
	if rest, said := cutStopPhrase(text, stop); said {
		return rest, true
	}
	body, _, ok := cutVoiceRewrite(text, rewrite)
	if !ok {
		return text, false
	}
	before, said := cutStopPhrase(body, stop)
	if !said {
		return text, false
	}
	// The command keeps its own start of sentence, or it wouldn't be found.
	all := phraseCommand(rewrite).FindAllStringSubmatchIndex(text, -1)
	command := text[all[len(all)-1][4]:]
	if before != "" && !strings.ContainsAny(before[len(before)-1:], ".!?") {
		before += "."
	}
	return strings.TrimSpace(before + " " + command), true
}

// cutEndings takes the stop and send phrases off the end of a piece, in
// whichever order they were said. The send phrase also stops the recording.
func cutEndings(text, stop, send, rewrite string) (rest string, stopped, sent bool) {
	for {
		if r, ok := cutStop(text, send, rewrite); ok {
			text, stopped, sent = r, true, true
		} else if r, ok := cutStop(text, stop, rewrite); ok {
			text, stopped = r, true
		} else {
			return text, stopped, sent
		}
	}
}

// voicePrompt is the AI instruction for a spoken request.
func voicePrompt(prompt, ask string) string {
	if strings.TrimSpace(prompt) == "" {
		prompt = defaultVoiceRewritePrompt
	}
	return strings.TrimSpace(prompt) + "\n" + ask
}
