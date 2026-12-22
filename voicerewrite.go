// voicerewrite.go: "… rewrite this, more polite" at the end of a hands-free
// dictation sends what came before it to the Rewrite AI with that request.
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

// voiceRequestWords is the longest request taken for one; past that,
// "rewrite this" was part of what the user was saying.
const voiceRequestWords = 20

// rewriteThis is the command. It has to follow punctuation, so that "can you
// rewrite this" stays ordinary text.
var rewriteThis = regexp.MustCompile(`(?i)([.!?…,]["'”’)]*\s+)(rewrite this)\b`)

// afterComma is what may follow "rewrite this" after only a comma, which is
// weaker than a full stop: nothing, punctuation, or the start of a request.
// "Before Friday, rewrite this section" is not one.
var afterComma = regexp.MustCompile(`(?i)^\s*($|[,.:;!?-]|(more|less|as|to|so|in|into|shorter|longer|simpler|politely|professionally|casually|formally)\b)`)

// cutVoiceRewrite splits text into what to rewrite and how. ask may be empty.
func cutVoiceRewrite(text string) (body, ask string, ok bool) {
	all := rewriteThis.FindAllStringSubmatchIndex(text, -1)
	if len(all) == 0 {
		return text, "", false
	}
	m := all[len(all)-1]
	if strings.HasPrefix(text[m[2]:], ",") && !afterComma.MatchString(text[m[5]:]) {
		return text, "", false
	}
	body = strings.TrimRight(strings.TrimSpace(text[:m[4]]), ",")
	ask = strings.TrimSpace(strings.TrimLeft(text[m[5]:], " ,.:;-"))
	if body == "" || len(strings.Fields(ask)) > voiceRequestWords {
		return text, "", false
	}
	return body, ask, true
}

// voicePrompt is the AI instruction for a spoken request.
func voicePrompt(prompt, ask string) string {
	if strings.TrimSpace(prompt) == "" {
		prompt = defaultVoiceRewritePrompt
	}
	return strings.TrimSpace(prompt) + "\n" + ask
}
