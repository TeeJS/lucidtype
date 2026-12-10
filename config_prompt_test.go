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
	mine := "My own prompt."
	if got := upgradeCleanerPrompt(mine); got != mine {
		t.Fatalf("edited prompt changed: %q", got)
	}
}
