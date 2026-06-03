// cleanup.go: the orchestrator behind the cleanup and rewrite hotkeys.
//
// Both hotkeys now run the SAME flow (runReviewFlow): copy the selection, then
// open the review/editing window (see review.go). The window transforms the
// text (cleanup, or one of the rewrite styles — switchable live), lets the user
// edit the result, and only on Apply do we paste it back over the selection.
//
// The "paste over selection" trick: Ctrl+C leaves the selection highlighted, so
// a later Ctrl+V overwrites it in place — program-agnostic, the same mechanism
// dictation's paste relies on. Because the review window steals focus, we
// capture the source window first (getForegroundWindow) and restore it
// (setForegroundWindow) right before the Apply paste.
//
// Charter non-negotiable: a failed or cancelled pass must NEVER corrupt or lose
// the user's original text. Every pre-window failure aborts without a window;
// Cancel/empty-result paste nothing.
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// cleanupTemperature is fixed (not a config knob): grammar/style fixing wants
// low-randomness, near-deterministic output.
const cleanupTemperature = 0.2

// replaceBusy is a single-flight guard shared by cleanup and rewrite. Each
// holds it for the entire flow — including the time the review window is open —
// so a second hotkey press is dropped rather than stacking windows.
var replaceBusy atomic.Bool

// cleanupHTTPClient is shared across requests. No per-client timeout — each
// request's deadline comes from the context built from the configured timeout.
var cleanupHTTPClient = &http.Client{}

// runCleanup / runRewrite are the hotkey entry points. They differ only in which
// selector the review window starts on.
func runCleanup() { runReviewFlow("cleanup") }
func runRewrite() { runReviewFlow(currentConfig().RewriteStyle) }

// transformText runs one LLM transform of `text` for the given selector option.
// "cleanup" uses the cleanup engine + prompt; the rewrite styles use the rewrite
// engine + that style's prompt. Built fresh from live config each call so edits
// in Settings/config.json apply immediately. This is the per-option callback the
// review window invokes (on a background goroutine) whenever the selector changes.
func transformText(option, text string) (string, error) {
	cfg := currentConfig()
	var llm LLMConfig
	var timeout time.Duration

	if option == "cleanup" {
		if !cfg.CleanerConfigured() {
			return "", fmt.Errorf("cleanup endpoint/model not configured (set them in Settings)")
		}
		llm = LLMConfig{
			Endpoint:         cfg.CleanerEndpoint,
			Model:            cfg.CleanerModel,
			APIKey:           cfg.APIKey,
			SystemPrompt:     cfg.CleanerSystemPrompt,
			Temperature:      cleanupTemperature,
			DisableReasoning: !cfg.CleanerEnableReasoning,
		}
		timeout = time.Duration(cfg.CleanerTimeoutMs) * time.Millisecond
	} else { // a rewrite style: professional / concise / confident / custom
		if !cfg.RewriteConfigured() {
			return "", fmt.Errorf("rewrite endpoint/model not configured (set them in Settings)")
		}
		llm = LLMConfig{
			Endpoint:         cfg.RewriteEndpoint,
			Model:            cfg.RewriteModel,
			APIKey:           cfg.RewriteResolvedAPIKey(),
			SystemPrompt:     cfg.RewritePromptForStyle(option),
			Temperature:      cleanupTemperature,
			DisableReasoning: !cfg.RewriteEnableReasoning,
		}
		timeout = time.Duration(cfg.RewriteTimeoutMs) * time.Millisecond
	}

	cleaner := NewLLMCleaner(llm, cleanupHTTPClient)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return cleaner.Clean(ctx, text)
}

// runReviewFlow copies the current selection, opens the review window starting
// on `startOption`, and (on Apply) pastes the edited result back over the
// selection. Single-flighted across cleanup and rewrite via replaceBusy.
func runReviewFlow(startOption string) {
	if !replaceBusy.CompareAndSwap(false, true) {
		log.Printf("review(%s): ignored — another cleanup/rewrite is already in progress", startOption)
		return
	}
	defer replaceBusy.Store(false)

	// Capture the source window BEFORE anything steals focus, so we can paste
	// back into it after the review window closes.
	srcHWND := getForegroundWindow()

	// (1) stale-clipboard guard: record the sequence number, copy, confirm it changed.
	beforeSeq := getClipboardSequenceNumber()
	if err := sendCtrlC(); err != nil {
		log.Printf("review(%s): send Ctrl+C failed: %v", startOption, err)
		cleanupFailBeep()
		return
	}
	if !waitClipboardChanged(beforeSeq, 1500*time.Millisecond) {
		// Nothing copied — almost always "nothing selected". Quiet no-op.
		log.Printf("review(%s): clipboard didn't change after Ctrl+C (nothing selected?); aborting", startOption)
		return
	}
	original, ok := readClipboardText()
	if !ok || strings.TrimSpace(original) == "" {
		log.Printf("review(%s): no usable text on clipboard after copy; aborting", startOption)
		return
	}

	// (2) Show the review window — it owns all transforms (cleanup + rewrite
	// styles, switchable, plus Refine on the edited text). It calls transformText
	// with either the original (on selector change) or the current edited text
	// (on Refine). Blocks until the user applies or cancels.
	applied, edited := showReviewWindow(original, startOption, transformText)
	if !applied {
		log.Printf("review(%s): cancelled; selection untouched", startOption)
		return
	}
	edited = strings.TrimSpace(edited)
	if edited == "" {
		// Pasting empty would blank the selection — treat as cancel.
		log.Printf("review(%s): empty result; nothing pasted", startOption)
		return
	}

	// (3) Return focus to the source window, then paste over the selection.
	setForegroundWindow(srcHWND)
	time.Sleep(100 * time.Millisecond) // let focus/caret settle before pasting
	if err := writeClipboardText(edited); err != nil {
		log.Printf("review(%s): write clipboard failed: %v", startOption, err)
		cleanupFailBeep()
		return
	}
	if err := sendCtrlV(); err != nil {
		log.Printf("review(%s): send Ctrl+V failed: %v", startOption, err)
		cleanupFailBeep()
		return
	}
	log.Printf("review(%s): applied %d chars", startOption, len(edited))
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

// cleanupFailBeep plays a distinct low double-beep so a genuine failure (copy,
// network, or paste error) is noticeable. NOT gated by NotifyBeep — it's the
// only signal that something went wrong. Nothing-selected / cancel are silent.
func cleanupFailBeep() {
	beep(300, 90)
	time.Sleep(60 * time.Millisecond)
	beep(300, 90)
}
