package main

import (
	"strings"
	"testing"
)

func TestUpgradeCleanerPrompt(t *testing.T) {
	if got := upgradeCleanerPrompt(oldDefaultCleanerSystemPrompts[0]); got != defaultCleanerSystemPrompt {
		t.Fatalf("old default not upgraded: %q", got)
	}
	if !strings.Contains(defaultCleanerSystemPrompt, "paragraphs") {
		t.Fatal("current default lacks the paragraph sentence")
	}
	// Every earlier default is upgraded, and the current one is never listed as old.
	for i, old := range oldDefaultCleanerSystemPrompts {
		if old == defaultCleanerSystemPrompt {
			t.Fatalf("old default %d is the current default", i)
		}
		if got := upgradeCleanerPrompt(old); got != defaultCleanerSystemPrompt {
			t.Fatalf("old default %d not upgraded", i)
		}
	}
	if !strings.HasPrefix(defaultCleanerSystemPrompt, "Clean up the user's speech-to-text transcription") ||
		!strings.HasSuffix(defaultCleanerSystemPrompt, "Output only the corrected text, without preamble, surrounding quotes, or explanation.") {
		t.Fatal("current default isn't T.J.'s 2026-12-11 prompt")
	}
	if strings.Contains(defaultCleanerSystemPrompt, "\r") {
		t.Fatal("current default has a carriage return")
	}
	mine := "My own prompt."
	if got := upgradeCleanerPrompt(mine); got != mine {
		t.Fatalf("edited prompt changed: %q", got)
	}
}
