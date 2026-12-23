// history.go: the 7-day history (what you dictated, and what you ran through
// Cleanup or Rewrite), and the newest entry for "paste last". Only words are
// kept, never audio.
//
// The file is history.jsonl in the data folder, one JSON object per line. It is
// small (a week of speech), so every change just rewrites it.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// historyKeep is how long an entry stays.
const historyKeep = 7 * 24 * time.Hour

const historyFilename = "history.jsonl"

// historyEntry is one dictation, or one Cleanup or Rewrite of selected text.
type historyEntry struct {
	Time time.Time `json:"time"`
	// Heard is the transcript, or the text that was selected. Final is what was
	// pasted after Cleanup or a Style; empty when nothing was changed, or
	// nothing was pasted.
	Heard string `json:"heard"`
	Final string `json:"final,omitempty"`
}

// Text is what "paste last" and Copy give back.
func (e historyEntry) Text() string {
	if e.Final != "" {
		return e.Final
	}
	return e.Heard
}

var (
	historyMu sync.Mutex // guards the file and lastDictated
	// lastDictated is kept in memory so "paste last" works even with the
	// history turned off.
	lastDictated string
	// historyPathFn is a variable so tests can use a temporary file.
	historyPathFn = func() string {
		dir := dataDir()
		if dir == "" {
			return ""
		}
		return filepath.Join(dir, historyFilename)
	}
)

// searchHistory returns the entries containing query, ignoring case.
func searchHistory(entries []historyEntry, query string) []historyEntry {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return entries
	}
	var out []historyEntry
	for _, e := range entries {
		if strings.Contains(strings.ToLower(e.Heard+"\n"+e.Final), query) {
			out = append(out, e)
		}
	}
	return out
}

// recordDictation remembers one finished dictation. final may be empty or the
// same as heard.
func recordDictation(heard, final string) {
	heard, final = trimDictation(heard), trimDictation(final)
	if final == heard {
		final = ""
	}
	if heard == "" {
		return
	}
	e := historyEntry{Time: time.Now(), Heard: heard, Final: final}
	historyMu.Lock()
	defer historyMu.Unlock()
	lastDictated = e.Text()
	if currentConfig().HistoryOff {
		return
	}
	writeHistory(append(readHistory(e.Time), e))
}

// lastDictationText returns the newest dictation: this run's, else the newest one
// still in the history file.
func lastDictationText() string {
	historyMu.Lock()
	defer historyMu.Unlock()
	if lastDictated != "" {
		return lastDictated
	}
	if es := readHistory(time.Now()); len(es) > 0 {
		return es[len(es)-1].Text()
	}
	return ""
}

// loadHistory returns the entries of the last 7 days, oldest first.
func loadHistory() []historyEntry {
	historyMu.Lock()
	defer historyMu.Unlock()
	return readHistory(time.Now())
}

// pruneHistory drops expired entries from the file. Run at startup, so old
// words expire even if nothing new is dictated (or the history is off).
func pruneHistory() {
	historyMu.Lock()
	defer historyMu.Unlock()
	path := historyPathFn()
	if path == "" {
		return
	}
	if _, err := os.Stat(path); err != nil {
		return
	}
	writeHistory(readHistory(time.Now()))
}

// clearHistory forgets everything, including the in-memory last dictation.
func clearHistory() error {
	historyMu.Lock()
	defer historyMu.Unlock()
	lastDictated = ""
	err := os.Remove(historyPathFn())
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// readHistory reads the file, skipping lines that don't parse and entries
// older than 7 days before now. Caller holds historyMu.
func readHistory(now time.Time) []historyEntry {
	path := historyPathFn()
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("history: read failed: %v", err)
		}
		return nil
	}
	var out []historyEntry
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, len(data)+1) // a long dictation is one long line
	for sc.Scan() {
		var e historyEntry
		if json.Unmarshal(sc.Bytes(), &e) != nil || now.Sub(e.Time) > historyKeep {
			continue
		}
		out = append(out, e)
	}
	return out
}

// writeHistory replaces the file (via a temporary file, so a crash can't leave
// half of one). Caller holds historyMu.
func writeHistory(entries []historyEntry) {
	path := historyPathFn()
	if path == "" {
		return
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf) // Encode ends each entry with a newline
	for _, e := range entries {
		if err := enc.Encode(e); err != nil {
			log.Printf("history: encode failed: %v", err)
			return
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Printf("history: %v", err)
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
		log.Printf("history: write failed: %v", err)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		log.Printf("history: replace failed: %v", err)
	}
}
