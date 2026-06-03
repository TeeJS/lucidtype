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

// replaceBusy is a single-flight guard SHARED by cleanup and rewrite. Each
// takes a network round-trip and drives the clipboard, so we never let two run
// at once — a second trigger while one is in flight is dropped.
var replaceBusy atomic.Bool

// cleanupHTTPClient is shared across requests. It has no per-client timeout —
// each request's deadline comes from the context built from the configured
// timeout.
var cleanupHTTPClient = &http.Client{}

// runCleanup performs one cleanup pass with the configured cleanup engine.
func runCleanup() {
	cfg := currentConfig()
	if !cfg.CleanerConfigured() {
		log.Print("cleanup: no endpoint/model configured; skipping (set them in Settings)")
		cleanupFailBeep()
		return
	}
	cleaner := NewLLMCleaner(LLMConfig{
		Endpoint:         cfg.CleanerEndpoint,
		Model:            cfg.CleanerModel,
		APIKey:           cfg.APIKey,
		SystemPrompt:     cfg.CleanerSystemPrompt,
		Temperature:      cleanupTemperature,
		DisableReasoning: !cfg.CleanerEnableReasoning,
	}, cleanupHTTPClient)
	runReplaceSelection("cleanup", cleaner, time.Duration(cfg.CleanerTimeoutMs)*time.Millisecond)
}

// runRewrite performs one rewrite pass, using rewrite mode's OWN engine config
// (endpoint/model/key/timeout/reasoning) and the prompt for the currently
// selected style (professional/concise/confident from config.json, or custom).
func runRewrite() {
	cfg := currentConfig()
	if !cfg.RewriteConfigured() {
		log.Print("rewrite: no endpoint/model configured; skipping (set them in Settings)")
		cleanupFailBeep()
		return
	}
	cleaner := NewLLMCleaner(LLMConfig{
		Endpoint:         cfg.RewriteEndpoint,
		Model:            cfg.RewriteModel,
		APIKey:           cfg.RewriteResolvedAPIKey(),
		SystemPrompt:     cfg.RewriteSystemPrompt(),
		Temperature:      cleanupTemperature,
		DisableReasoning: !cfg.RewriteEnableReasoning,
	}, cleanupHTTPClient)
	runReplaceSelection("rewrite("+cfg.RewriteStyle+")", cleaner, time.Duration(cfg.RewriteTimeoutMs)*time.Millisecond)
}

// runReplaceSelection is the shared copy → transform → paste-over flow behind
// both cleanup and rewrite. label appears only in log lines. Every failure
// path bails WITHOUT pasting, so the user's selection is never lost (the
// charter non-negotiable). Single-flighted across both modes via replaceBusy.
func runReplaceSelection(label string, cleaner Cleaner, timeout time.Duration) {
	if !replaceBusy.CompareAndSwap(false, true) {
		log.Printf("%s: ignored — another cleanup/rewrite is already in progress", label)
		return
	}
	defer replaceBusy.Store(false)

	// (1) Record the clipboard sequence number BEFORE copying — the stale-
	// clipboard guard: if we read before the target app services our Ctrl+C,
	// we'd transform the WRONG text. The sequence number tells us the copy
	// genuinely landed (see waitClipboardChanged).
	beforeSeq := getClipboardSequenceNumber()

	// (2) Copy the selection. It stays highlighted, which lets the Ctrl+V in
	// step 7 overwrite it in place.
	if err := sendCtrlC(); err != nil {
		log.Printf("%s: send Ctrl+C failed: %v", label, err)
		cleanupFailBeep()
		return
	}

	// (3) Wait for the clipboard to actually change. If it doesn't, nothing was
	// selected (or the copy was blocked) — quiet no-op, not a real failure.
	if !waitClipboardChanged(beforeSeq, 1500*time.Millisecond) {
		log.Printf("%s: clipboard didn't change after Ctrl+C (nothing selected?); aborting", label)
		return
	}

	// (4) Read what we copied.
	text, ok := readClipboardText()
	if !ok || strings.TrimSpace(text) == "" {
		log.Printf("%s: no usable text on clipboard after copy; aborting", label)
		return
	}

	// (5) Transform it, bounded by the configured timeout.
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	start := time.Now()
	out, err := cleaner.Clean(ctx, text)
	if err != nil {
		// Failure contract: leave the selection untouched.
		log.Printf("%s: failed after %s: %v", label, time.Since(start).Round(time.Millisecond), err)
		cleanupFailBeep()
		return
	}
	log.Printf("%s: %d -> %d chars in %s", label, len(text), len(out), time.Since(start).Round(time.Millisecond))

	// (6) No change → nothing to paste; avoid a pointless clipboard write/flicker.
	if out == text {
		log.Printf("%s: no changes needed; leaving selection as-is", label)
		return
	}

	// (7) Put the result on the clipboard and paste it over the selection.
	if err := writeClipboardText(out); err != nil {
		log.Printf("%s: write clipboard failed: %v", label, err)
		cleanupFailBeep()
		return
	}
	if err := sendCtrlV(); err != nil {
		log.Printf("%s: send Ctrl+V failed: %v", label, err)
		cleanupFailBeep()
		return
	}
	// Success: the result has replaced the selection; we leave it on the
	// clipboard (same reasoning as dictation's paste — see paster.go).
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
