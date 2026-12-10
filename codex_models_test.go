package main

import "testing"

func TestParseCodexModels(t *testing.T) {
	b := []byte(`{"fetched_at":"x","models":[
		{"slug":"gpt-reserve","visibility":"hide"},
		{"slug":"gpt-6-astra","visibility":"list"},
		{"slug":"gpt-5.6-sol","visibility":"hide"},
		{"slug":"gpt-5.6-luna","visibility":"list"}]}`)
	got := parseCodexModels(b)
	if len(got) != 2 || got[0] != "gpt-6-astra" || got[1] != "gpt-5.6-luna" {
		t.Fatalf("got %q", got)
	}
	if parseCodexModels([]byte("not json")) != nil {
		t.Fatal("bad JSON should give nil")
	}
}
