package main

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestParseCodexModels(t *testing.T) {
	// The shape `codex debug models` prints (and models_cache.json had).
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

// resetCodexModelList gives one test a clean, fake "ask Codex" and returns a
// pointer to how many times Codex was asked.
func resetCodexModelList(t *testing.T, fetch func() ([]string, error)) *int {
	t.Helper()
	c := &codexModelList
	oldFetch, oldNow := c.fetch, c.now
	asked := 0
	var mu sync.Mutex
	c.Lock()
	c.models, c.have, c.running, c.waiters = nil, false, false, nil
	c.fetch = func(context.Context) ([]string, error) {
		mu.Lock()
		asked++
		mu.Unlock()
		return fetch()
	}
	c.Unlock()
	t.Cleanup(func() {
		c.Lock()
		c.fetch, c.now = oldFetch, oldNow
		c.models, c.have, c.running, c.waiters = nil, false, false, nil
		c.Unlock()
	})
	return &asked
}

// waitModels calls loadCodexModels and waits for its answer.
func waitModels(t *testing.T) []string {
	t.Helper()
	ch := make(chan []string, 1)
	loadCodexModels(func(m []string) { ch <- m })
	select {
	case m := <-ch:
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("loadCodexModels never answered")
		return nil
	}
}

func TestLoadCodexModelsAsksOnceThenRemembers(t *testing.T) {
	asked := resetCodexModelList(t, func() ([]string, error) { return []string{"a", "b"}, nil })
	if _, ok := codexModelsCached(); ok {
		t.Fatal("nothing should be remembered yet")
	}
	if m := waitModels(t); len(m) != 2 || m[0] != "a" {
		t.Fatalf("got %q", m)
	}
	if m := waitModels(t); len(m) != 2 {
		t.Fatalf("second ask got %q", m)
	}
	if *asked != 1 {
		t.Fatalf("Codex should be asked once, was asked %d times", *asked)
	}
	if m, ok := codexModelsCached(); !ok || len(m) != 2 {
		t.Fatalf("cached = %q, %v", m, ok)
	}

	// Once the answer is old, Codex is asked again.
	codexModelList.Lock()
	codexModelList.now = func() time.Time { return time.Now().Add(codexModelsMaxAge + time.Minute) }
	codexModelList.Unlock()
	if _, ok := codexModelsCached(); ok {
		t.Fatal("an old answer must not count as fresh")
	}
	waitModels(t)
	if *asked != 2 {
		t.Fatalf("want a second ask after the answer aged, got %d", *asked)
	}
}

func TestLoadCodexModelsFailureMeansNoList(t *testing.T) {
	asked := resetCodexModelList(t, func() ([]string, error) { return nil, errors.New("codex not found") })
	if m := waitModels(t); len(m) != 0 {
		t.Fatalf("a failed ask must give no list, got %q", m)
	}
	// The failure is remembered too, so Settings doesn't start Codex again
	// every time it opens.
	if m, ok := codexModelsCached(); !ok || len(m) != 0 {
		t.Fatalf("cached = %q, %v", m, ok)
	}
	waitModels(t)
	if *asked != 1 {
		t.Fatalf("asked %d times, want 1", *asked)
	}
}
