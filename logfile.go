// logfile.go: the log file, and keeping only the last few days of it. The log
// holds the words you dictate, so it must not grow for ever (Settings →
// General → Log, default 7 days).
package main

import (
	"bytes"
	"log"
	"os"
	"sync"
	"time"
)

// defaultLogKeepDays is used until the config is read, and by a config without
// the setting.
const defaultLogKeepDays = 7

// logFile is the log's destination. It can be trimmed while the program runs.
type logFile struct {
	mu   sync.Mutex
	path string
	f    *os.File
}

// theLog is the open log file, or nil if logging couldn't be set up.
var theLog *logFile

func openLogFile(path string) (*logFile, error) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	return &logFile{path: path, f: f}, nil
}

func (l *logFile) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return len(p), nil
	}
	return l.f.Write(p)
}

// trim drops the lines older than cutoff. The file is closed while it is
// rewritten: Windows can't shorten a file that is open for appending.
func (l *logFile) trim(cutoff time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	data, err := os.ReadFile(l.path)
	if err != nil {
		return err
	}
	kept := trimLogLines(data, cutoff)
	if len(kept) == len(data) {
		return nil
	}
	if l.f != nil {
		l.f.Close()
	}
	writeErr := os.WriteFile(l.path, kept, 0o644)
	f, openErr := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if openErr != nil {
		l.f = nil
		return openErr
	}
	l.f = f
	return writeErr
}

// logStampLayout is the start of every line (log.LstdFlags).
const logStampLayout = "2006/01/02 15:04:05"

// trimLogLines returns the part of a log from cutoff on. A line without a date
// (the rest of a multi-line message) goes with the line above it.
func trimLogLines(data []byte, cutoff time.Time) []byte {
	var out []byte
	keep := false
	for _, line := range bytes.SplitAfter(data, []byte("\n")) {
		if len(line) >= len(logStampLayout) {
			t, err := time.ParseInLocation(logStampLayout, string(line[:len(logStampLayout)]), cutoff.Location())
			if err == nil {
				keep = !t.Before(cutoff)
			}
		}
		if keep {
			out = append(out, line...)
		}
	}
	return out
}

// trimLog applies the "keep the log for N days" setting.
func trimLog() {
	if theLog == nil {
		return
	}
	days := currentConfig().LogKeepDays
	if days < 1 {
		days = defaultLogKeepDays
	}
	if err := theLog.trim(time.Now().AddDate(0, 0, -days)); err != nil {
		log.Printf("log: trimming failed: %v", err)
	}
}

// keepLogTrimmed trims now and then once a day, for a LucidType that stays
// running.
func keepLogTrimmed() {
	trimLog()
	go func() {
		for range time.Tick(24 * time.Hour) {
			trimLog()
		}
	}()
}
