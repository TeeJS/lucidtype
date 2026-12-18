// codex_models.go: which models the user's Codex may use.
//
// We ask the Codex that LucidType actually runs: `codex debug models` prints
// its model list as JSON. Entries with visibility "list" are the ones that
// Codex lets the signed-in account pick.
//
// Why not read ~/.codex/models_cache.json, as LucidType 0.4.1 did? That file
// is shared by every copy of Codex on the PC, and whichever ran last rewrites
// it. A newer copy (the Codex desktop app carries its own) writes models that
// an older command-line copy is not allowed to use. LucidType then offered
// them, and every request failed with "model is not supported" (found on
// T.J.'s PC, 2026-12-17). Asking the same program we run can't disagree with
// it.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"time"
)

// codexModelsTimeout bounds the "which models?" question. It normally takes
// well under a second. The limit is generous because the question runs in
// the background anyway, and codex.exe (284 MB) can take many seconds just
// to load from a hard disk that has gone to sleep; a short limit made the
// Model line vanish from Settings for a minute after every break.
const codexModelsTimeout = 30 * time.Second

// codexModelsMaxAge is how long an answer is reused. Settings can be opened
// many times; the list only changes when Codex is updated or the plan does.
const codexModelsMaxAge = 10 * time.Minute

// codexModelsRetryAfter is how long a FAILED question is remembered (as "no
// list"). Short, so the list appears soon after the user installs Codex or
// signs in, but a PC without Codex doesn't start a process every time
// Settings opens.
const codexModelsRetryAfter = time.Minute

// codexModelList is the remembered answer. fetch and now are seams for the
// tests.
var codexModelList = struct {
	sync.Mutex
	models  []string
	at      time.Time
	have    bool
	running bool
	waiters []func([]string) // callers waiting on a question already asked
	fetch   func(ctx context.Context) ([]string, error)
	now     func() time.Time
}{fetch: fetchCodexModels, now: time.Now}

// codexModelsCached returns the remembered list, and whether there is one
// that is still fresh. It never starts Codex, so it is safe on Fyne's thread.
func codexModelsCached() ([]string, bool) {
	c := &codexModelList
	c.Lock()
	defer c.Unlock()
	maxAge := codexModelsMaxAge
	if len(c.models) == 0 {
		maxAge = codexModelsRetryAfter
	}
	if c.have && c.now().Sub(c.at) < maxAge {
		return append([]string(nil), c.models...), true
	}
	return nil, false
}

// loadCodexModels calls done with the model list, always on a background
// goroutine, asking Codex first if the remembered answer is missing or old.
// The list is empty when Codex isn't installed, isn't signed in, or the
// question failed; LucidType then offers no list and Codex uses its own
// default model. Several callers at once share one run of Codex.
func loadCodexModels(done func([]string)) {
	if models, ok := codexModelsCached(); ok {
		go done(models)
		return
	}
	c := &codexModelList
	c.Lock()
	c.waiters = append(c.waiters, done)
	if c.running {
		c.Unlock()
		return
	}
	c.running = true
	c.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), codexModelsTimeout)
		defer cancel()
		models, err := c.fetch(ctx)
		if err != nil {
			log.Printf("codex: couldn't get the model list: %v", err)
		}
		c.Lock()
		// A failed question is remembered too, for codexModelsRetryAfter.
		c.models, c.at, c.have, c.running = models, c.now(), true, false
		waiters := c.waiters
		c.waiters = nil
		c.Unlock()
		for _, w := range waiters {
			w(append([]string(nil), models...))
		}
	}()
}

// fetchCodexModels runs `codex debug models` once. Same launch rules as a
// cleanup (cleaner_cli.go): the .exe directly, no shell, no window.
//
// "debug" is Codex's own word for this command, so it could change in a
// later Codex. If it fails we simply have no list (see loadCodexModels).
func fetchCodexModels(ctx context.Context) ([]string, error) {
	exe, err := findCLI("codex")
	if err != nil {
		return nil, err
	}
	var stdout bytes.Buffer
	cmd := newCLICommand(ctx, exe, "debug", "models")
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, errors.New("Codex took too long to answer")
		}
		return nil, err
	}
	models := parseCodexModels(stdout.Bytes())
	if len(models) == 0 {
		return nil, errors.New("Codex listed no models")
	}
	return models, nil
}

// parseCodexModels pulls the pickable models out of Codex's JSON, in Codex's
// own order (newest first). Split out so it can be tested without Codex.
func parseCodexModels(b []byte) []string {
	var list struct {
		Models []struct {
			Slug       string `json:"slug"`
			Visibility string `json:"visibility"`
		} `json:"models"`
	}
	if json.Unmarshal(b, &list) != nil {
		return nil
	}
	var out []string
	for _, m := range list.Models {
		if m.Slug != "" && m.Visibility == "list" {
			out = append(out, m.Slug)
		}
	}
	return out
}
