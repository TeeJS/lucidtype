// cleanup.go: the cleanup-mode orchestrator. Triggered by the cleanup hotkey,
// it copies the current selection, sends it to the configured Cleaner, and
// pastes the cleaned text back over the (still-highlighted) selection.
//
// The whole flow is built around the charter's non-negotiable: a failed or
// declined cleanup must NEVER corrupt or lose the user's original text. Every
// failure path below bails out WITHOUT pasting, so the selection is left
// exactly as the user had it.
//
// The "paste over selection" trick: Ctrl+C leaves the selection highlighted,
// so a later Ctrl+V of the cleaned text overwrites it in place — the same
// program-agnostic mechanism dictation's paste relies on.
package main

import (
	"context"
	"log"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// cleanupTemperature is fixed (not a config knob): grammar fixing wants
// low-randomness, near-deterministic output.
const cleanupTemperature = 0.2

// cleanupBusy is a single-flight guard. A cleanup takes a beat (a network
// round-trip), and overlapping runs would fight over the clipboard, so while
// one is in flight further triggers are dropped.
var cleanupBusy atomic.Bool

// cleanupHTTPClient is shared across cleanups. It has no per-client timeout —
// each request's deadline comes from the context built from CleanerTimeoutMs.
var cleanupHTTPClient = &http.Client{}

// runCleanup performs one cleanup pass. Safe to call from the hotkey goroutine;
// it returns immediately if another cleanup is already running.
func runCleanup() {
	if !cleanupBusy.CompareAndSwap(false, true) {
		log.Print("cleanup: ignored — a cleanup is already in progress")
		return
	}
	defer cleanupBusy.Store(false)

	cfg := currentConfig()
	if !cfg.CleanerConfigured() {
		log.Print("cleanup: no endpoint/model configured; skipping (set them in Settings)")
		cleanupFailBeep()
		return
	}

	// (1) Record the clipboard sequence number BEFORE copying. This is the
	// stale-clipboard guard: if we read the clipboard before the target app
	// finished servicing our Ctrl+C, we'd clean the WRONG text and paste it
	// over the selection. Comparing the sequence number tells us the copy
	// genuinely landed.
	beforeSeq := getClipboardSequenceNumber()

	// (2) Copy the current selection. It stays highlighted, which is what lets
	// the Ctrl+V in step 7 overwrite it in place.
	if err := sendCtrlC(); err != nil {
		log.Printf("cleanup: send Ctrl+C failed: %v", err)
		cleanupFailBeep()
		return
	}

	// (3) Wait for the clipboard to actually change. If it never does within
	// the window, there was probably nothing selected (Ctrl+C copied nothing),
	// or the copy was blocked — either way, abort without touching anything.
	if !waitClipboardChanged(beforeSeq, 1500*time.Millisecond) {
		// Nothing got copied — almost always "nothing was selected" (or the app
		// copied nothing on an empty Ctrl+C). That's not a real failure, so we
		// no-op quietly rather than beep.
		log.Print("cleanup: clipboard didn't change after Ctrl+C (nothing selected?); aborting")
		return
	}

	// (4) Read what we copied.
	text, ok := readClipboardText()
	if !ok || strings.TrimSpace(text) == "" {
		// Nothing usable to clean — quiet no-op, same as the nothing-selected case.
		log.Print("cleanup: no usable text on clipboard after copy; aborting")
		return
	}

	// (5) Clean it via the configured engine, bounded by the configured timeout.
	// Built fresh from the live config so endpoint/model/prompt changes apply
	// without a restart.
	cleaner := NewLLMCleaner(LLMConfig{
		Endpoint:         cfg.CleanerEndpoint,
		Model:            cfg.CleanerModel,
		APIKey:           cfg.APIKey,
		SystemPrompt:     cfg.CleanerSystemPrompt,
		Temperature:      cleanupTemperature,
		DisableReasoning: !cfg.CleanerEnableReasoning,
	}, cleanupHTTPClient)

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.CleanerTimeoutMs)*time.Millisecond)
	defer cancel()

	start := time.Now()
	cleaned, err := cleaner.Clean(ctx, text)
	if err != nil {
		// Failure contract: leave the selection untouched.
		log.Printf("cleanup: cleaner failed after %s: %v", time.Since(start).Round(time.Millisecond), err)
		cleanupFailBeep()
		return
	}
	log.Printf("cleanup: cleaned %d -> %d chars in %s", len(text), len(cleaned), time.Since(start).Round(time.Millisecond))

	// (6) If the cleaner returned the text unchanged, there's nothing to paste —
	// skip it to avoid a pointless clipboard write and paste flicker.
	if cleaned == text {
		log.Print("cleanup: no changes needed; leaving selection as-is")
		return
	}

	// (7) Put the cleaned text on the clipboard and paste it over the selection.
	if err := writeClipboardText(cleaned); err != nil {
		log.Printf("cleanup: write clipboard failed: %v", err)
		cleanupFailBeep()
		return
	}
	if err := sendCtrlV(); err != nil {
		log.Printf("cleanup: send Ctrl+V failed: %v", err)
		cleanupFailBeep()
		return
	}
	// Success: the cleaned text has replaced the selection. We intentionally
	// leave it on the clipboard (same reasoning as dictation's paste — see
	// paster.go's note on the clipboard-restore race).
}

// waitClipboardChanged polls the clipboard sequence number until it differs
// from before, or the timeout elapses. Returns true if it changed.
func waitClipboardChanged(before uint32, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if getClipboardSequenceNumber() != before {
			return true
		}
		time.Sleep(15 * time.Millisecond)
	}
	return getClipboardSequenceNumber() != before
}

// cleanupFailBeep plays a distinct low double-beep so a failed cleanup is
// noticeable. Cleanup has no visual indicator (on failure the selection is
// simply unchanged), so unlike the dictation chimes this is NOT gated by the
// NotifyBeep setting — it's the only signal that a cleanup didn't take.
func cleanupFailBeep() {
	beep(300, 90)
	time.Sleep(60 * time.Millisecond)
	beep(300, 90)
}
