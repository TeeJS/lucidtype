package main

import "testing"

func TestCutVoiceRewrite(t *testing.T) {
	for _, c := range []struct {
		text, body, ask string
		ok              bool
	}{
		{"I can't make it. Rewrite this, more polite.", "I can't make it.", "more polite.", true},
		{"See you Friday. Rewrite this.", "See you Friday.", "", true},
		{"We shipped the pipe, rewrite this more polite", "We shipped the pipe", "more polite", true},
		{"Before Friday, rewrite this section.", "Before Friday, rewrite this section.", "", false},
		{"Can you rewrite this by Friday?", "Can you rewrite this by Friday?", "", false},
		{"Rewrite this, please.", "Rewrite this, please.", "", false},
	} {
		body, ask, ok := cutVoiceRewrite(c.text)
		if body != c.body || ask != c.ask || ok != c.ok {
			t.Errorf("cutVoiceRewrite(%q) = %q, %q, %v", c.text, body, ask, ok)
		}
	}
}

func TestPromptForApp(t *testing.T) {
	rules := []AppRule{{App: "teams", Instructions: "Be casual."}, {App: "outlook"}}
	if got := promptForApp("P", "Also:", "Chat | Microsoft Teams", rules); got != "P\n\nAlso:\nBe casual." {
		t.Errorf("matching app: %q", got)
	}
	if got := promptForApp("P", "Also:", "Inbox - Outlook", rules); got != "P" {
		t.Errorf("a rule with no instructions: %q", got)
	}
}
