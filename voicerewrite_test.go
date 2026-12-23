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
		body, ask, ok := cutVoiceRewrite(c.text, "rewrite this")
		if body != c.body || ask != c.ask || ok != c.ok {
			t.Errorf("cutVoiceRewrite(%q) = %q, %q, %v", c.text, body, ask, ok)
		}
	}
}

func TestCutStop(t *testing.T) {
	for _, c := range []struct {
		text, want string
		said       bool
	}{
		{"Ship it. Rewrite this politely. That's all.", "Ship it. Rewrite this politely.", true},
		{"Ship it. That's all. Rewrite this politely.", "Ship it. Rewrite this politely.", true},
		{"Ship it, that's all, rewrite this politely.", "Ship it. rewrite this politely.", true},
		{"Ship it. Rewrite this politely.", "Ship it. Rewrite this politely.", false},
	} {
		got, said := cutStop(c.text, "that's all", "rewrite this")
		if got != c.want || said != c.said {
			t.Errorf("cutStop(%q) = %q, %v", c.text, got, said)
		}
	}
	if _, ask, ok := cutVoiceRewrite("Ship it. Fix it up, shorter.", "fix it up"); !ok || ask != "shorter." {
		t.Errorf("own phrase: %q, %v", ask, ok)
	}
}

func TestCutEndings(t *testing.T) {
	for _, c := range []struct {
		text, want    string
		stopped, sent bool
	}{
		{"On my way. Send it.", "On my way.", true, true},
		{"On my way. That's all. Send it.", "On my way.", true, true},
		{"On my way. Send it. That's all.", "On my way.", true, true},
		{"On my way. That's all.", "On my way.", true, false},
		{"On my way.", "On my way.", false, false},
	} {
		got, stopped, sent := cutEndings(c.text, "that's all", "send it", "rewrite this")
		if got != c.want || stopped != c.stopped || sent != c.sent {
			t.Errorf("cutEndings(%q) = %q, %v, %v", c.text, got, stopped, sent)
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
