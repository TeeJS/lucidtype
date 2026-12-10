package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// A config that never chose Apple speech (every Windows config) must not
// gain a speech_engine line, so config.json on Windows stays as it was.
func TestSpeechEngineOmittedByDefault(t *testing.T) {
	b, err := json.Marshal(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "speech_engine") {
		t.Errorf("default config writes speech_engine: %s", b)
	}
	c := DefaultConfig()
	c.SpeechEngine = speechEngineApple
	b, _ = json.Marshal(c)
	if !strings.Contains(string(b), `"speech_engine":"apple"`) {
		t.Errorf("apple choice not saved: %s", b)
	}
}
