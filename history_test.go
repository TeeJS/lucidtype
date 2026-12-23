package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func useTempHistory(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), historyFilename)
	oldFn, oldCfg := historyPathFn, appConfig.Load()
	historyPathFn = func() string { return path }
	cfg := DefaultConfig()
	appConfig.Store(&cfg)
	lastDictated = ""
	t.Cleanup(func() {
		historyPathFn = oldFn
		appConfig.Store(oldCfg)
		lastDictated = ""
	})
	return path
}

func TestHistoryRecordAndLast(t *testing.T) {
	useTempHistory(t)
	recordDictation("first one", "")
	recordDictation("um second one", "Second one.")
	recordDictation("   ", "")

	got := loadHistory()
	if len(got) != 2 || got[0].Heard != "first one" || got[1].Final != "Second one." {
		t.Fatalf("history = %+v", got)
	}
	lastDictated = "" // as after a restart
	if s := lastDictationText(); s != "Second one." {
		t.Errorf("last = %q", s)
	}
}

func TestHistoryExpires(t *testing.T) {
	useTempHistory(t)
	writeHistory([]historyEntry{
		{Time: time.Now().Add(-historyKeep - time.Hour), Heard: "old"},
		{Time: time.Now().Add(-time.Hour), Heard: "new"},
	})
	pruneHistory()
	got := loadHistory()
	if len(got) != 1 || got[0].Heard != "new" {
		t.Fatalf("history = %+v", got)
	}
}

func TestHistoryOffKeepsOnlyTheLastInMemory(t *testing.T) {
	path := useTempHistory(t)
	cfg := currentConfig()
	cfg.HistoryOff = true
	appConfig.Store(&cfg)

	recordDictation("not written", "")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("history file exists with history off (err=%v)", err)
	}
	if s := lastDictationText(); s != "not written" {
		t.Errorf("last = %q", s)
	}
}

func TestSearchHistory(t *testing.T) {
	es := []historyEntry{{Heard: "steel pipe"}, {Heard: "hi", Final: "Hello, Bob."}}
	if got := searchHistory(es, " BOB "); len(got) != 1 || got[0].Heard != "hi" {
		t.Errorf("searchHistory = %v", got)
	}
	if got := searchHistory(es, ""); len(got) != 2 {
		t.Errorf("empty search = %v", got)
	}
}
