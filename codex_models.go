// codex_models.go: which models the user's Codex sign-in may use.
//
// The Codex CLI keeps the list it last got from OpenAI in
// ~/.codex/models_cache.json. Entries with visibility "list" are the ones
// the signed-in account can pick; the others are hidden or internal.
// Settings shows these in a dropdown, so the user can't pick a model their
// plan rejects (which is how "gpt-6.1-sol is not supported" happened).
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// codexModels returns the account's pickable models, in Codex's own order
// (newest first). Empty if Codex isn't installed or hasn't run yet.
func codexModels() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(home, ".codex", "models_cache.json"))
	if err != nil {
		return nil
	}
	return parseCodexModels(b)
}

// parseCodexModels is the pure part of codexModels, split out for tests.
func parseCodexModels(b []byte) []string {
	var cache struct {
		Models []struct {
			Slug       string `json:"slug"`
			Visibility string `json:"visibility"`
		} `json:"models"`
	}
	if json.Unmarshal(b, &cache) != nil {
		return nil
	}
	var out []string
	for _, m := range cache.Models {
		if m.Slug != "" && m.Visibility == "list" {
			out = append(out, m.Slug)
		}
	}
	return out
}

// defaultCodexModel is used when no model is saved: the first allowed one,
// or "" (let Codex use its own setting) if the list is unknown.
func defaultCodexModel() string {
	if m := codexModels(); len(m) > 0 {
		return m[0]
	}
	return ""
}
