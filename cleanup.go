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
	"errors"
	"log"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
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
	return transformIn("", option, text)
}

// transformFor is transformText for text going into the window with this
// title, so that app's extra instructions apply.
func transformFor(title string) func(option, text string) (string, error) {
	return func(option, text string) (string, error) { return transformIn(title, option, text) }
}

// transformIn does the work. option may also be voiceOption plus a spoken
// request, which goes to the Rewrite AI.
func transformIn(title, option, text string) (string, error) {
	cfg := currentConfig()
	var spec aiSpec
	if option == "cleanup" {
		if !cfg.CleanerConfigured() {
			return "", &settingsLinkedError{err: errors.New("Cleanup's AI isn't set up yet"), tab: "Cleanup", button: "Set up Cleanup"}
		}
		spec = aiSpec{
			Backend: cfg.CleanerBackend, Prompt: cfg.CleanerSystemPrompt,
			Endpoint: cfg.CleanerEndpoint, Model: cfg.CleanerModel, APIKey: cfg.APIKey,
			OwuiURL: cfg.CleanerOwuiURL, OwuiKey: cfg.CleanerOwuiAPIKey, OwuiModel: cfg.CleanerOwuiModel,
			CodexModel: cfg.CleanerCodexModel,
			Reasoning:  cfg.CleanerEnableReasoning, TimeoutMs: cfg.CleanerTimeoutMs,
		}
	} else { // a rewrite style: professional / concise / confident / custom
		if !cfg.RewriteConfigured() {
			return "", &settingsLinkedError{err: errors.New("Rewrite's AI isn't set up yet"), tab: "Rewrite", button: "Set up Rewrite"}
		}
		spec = aiSpec{
			Backend: cfg.RewriteBackend, Prompt: cfg.RewritePromptForStyle(option),
			Endpoint: cfg.RewriteEndpoint, Model: cfg.RewriteModel, APIKey: cfg.RewriteResolvedAPIKey(),
			OwuiURL: cfg.RewriteOwuiURL, OwuiKey: cfg.RewriteOwuiAPIKey, OwuiModel: cfg.RewriteOwuiModel,
			CodexModel: cfg.RewriteCodexModel,
			Reasoning:  cfg.RewriteEnableReasoning, TimeoutMs: cfg.RewriteTimeoutMs,
		}
	}
	if ask, ok := strings.CutPrefix(option, voiceOption); ok {
		spec.Prompt = voicePrompt(cfg.VoiceRewritePrompt, ask)
	}
	spec.Prompt = promptForApp(spec.Prompt, cfg.AppPrompt, title, cfg.AppRules)
	spec.Prompt = promptWithTerms(spec.Prompt, cfg.TermsPrompt, cfg.Terms)
	spec.ClaudeToken = cfg.ClaudeToken
	spec.ClaudeModel = cfg.ClaudeModel
	spec.ClaudeFrame = cfg.ClaudeFramePrompt
	spec.CodexInstructions = cfg.CodexInstructions
	spec.SettingsTab = settingsTabForOption(option)

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(spec.TimeoutMs)*time.Millisecond)
	defer cancel()
	start := time.Now()
	out, err := newCleaner(spec).Clean(ctx, text)
	log.Printf("transform(%s) via %s: %.2fs, err=%v", strings.SplitN(option, ":", 2)[0], normalizeBackend(spec.Backend), time.Since(start).Seconds(), err)
	// A timeout or a missing program is fixed in Settings: say which tab, so
	// the error can come with a button there (ai_errors.go).
	return out, linkAIErrorToSettings(err, timedOut(ctx), spec.SettingsTab)
}

// settingsTabForOption is the Settings tab where an option's AI is chosen:
// "Cleanup" for cleanup, "Rewrite" for every style. Notices use it to take
// the user straight to the right tab.
func settingsTabForOption(option string) string {
	if option == "cleanup" {
		return "Cleanup"
	}
	return "Rewrite"
}

// aiSpec is one mode's AI settings, gathered from config.
type aiSpec struct {
	Backend, Prompt             string
	Endpoint, Model, APIKey     string
	OwuiURL, OwuiKey, OwuiModel string
	ClaudeToken                 string
	ClaudeModel, ClaudeFrame    string
	CodexModel                  string
	CodexInstructions           string
	SettingsTab                 string
	Reasoning                   bool
	TimeoutMs                   int
}

// newCleaner builds the Cleaner for a mode's chosen backend.
func newCleaner(s aiSpec) Cleaner {
	switch normalizeBackend(s.Backend) {
	case backendClaude, backendCodex, backendCopilot:
		return &CLICleaner{Backend: normalizeBackend(s.Backend), SystemPrompt: s.Prompt, ClaudeToken: s.ClaudeToken,
			ClaudeModel: s.ClaudeModel, ClaudeFrame: s.ClaudeFrame,
			CodexModel: s.CodexModel, CodexInstructions: s.CodexInstructions, SettingsTab: s.SettingsTab}
	case backendOWUI:
		// Open WebUI speaks the same chat-completions API under /api. No
		// "thinking" flag: Bedrock doesn't send it there either.
		return NewLLMCleaner(LLMConfig{
			Endpoint: owuiAPIBase(s.OwuiURL), Model: s.OwuiModel, APIKey: s.OwuiKey,
			SystemPrompt: s.Prompt, Temperature: cleanupTemperature,
		}, cleanupHTTPClient)
	}
	return NewLLMCleaner(LLMConfig{
		Endpoint: s.Endpoint, Model: s.Model, APIKey: s.APIKey,
		SystemPrompt: s.Prompt, Temperature: cleanupTemperature,
		DisableReasoning: !s.Reasoning,
	}, cleanupHTTPClient)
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
	// back into it after the review window closes. (sourceApp is an HWND on
	// Windows, the frontmost app on macOS; see paster_<os>.go.)
	src := captureSourceApp()

	// Clipboard-only mode (macOS, the user's choice; always false on
	// Windows): no keystrokes. The user copied the text (Cmd+C) before the
	// hotkey, so we use the clipboard as it is.
	clipOnly := clipboardOnly()

	// (1) stale-clipboard guard: record the sequence number, copy, confirm it changed.
	// The clipboard is only borrowed: once the selection is read, what was
	// there goes back (if the user asked), so it is usable while reviewing.
	var held heldClipboard
	if !clipOnly {
		held = holdClipboard()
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
	}
	original, ok := readClipboardTextWait(time.Second)
	held.restore()
	if !ok || strings.TrimSpace(original) == "" {
		log.Printf("review(%s): no usable text on clipboard after copy; aborting", startOption)
		return
	}

	// (2) Show the review window — it owns all transforms (cleanup + rewrite
	// styles, switchable, plus Refine on the edited text). It calls transformText
	// with either the original (on selector change) or the current edited text
	// (on Refine). Blocks until the user applies or cancels.
	applied, edited := showReviewWindow(original, startOption, transformFor(appTitle(src)), src)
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
	// Re-attach the whitespace the original selection started/ended with. The
	// LLM (and the TrimSpace just above) strip newlines from the edges of the
	// cleaned text, but the selection may have included them — e.g. a paragraph
	// grabbed together with the blank line after it. Pasting without that
	// trailing newline collapses the spacing below the replaced block.
	leading, trailing := edgeWhitespace(original)
	edited = leading + edited + trailing

	// (3) Return focus to the source window, then paste over the selection.
	recordDictation(original, edited)
	restoreSourceApp(src)
	time.Sleep(100 * time.Millisecond) // let focus/caret settle before pasting
	held = holdClipboard() // again: it may have changed during the review
	if err := writeClipboardText(edited); err != nil {
		log.Printf("review(%s): write clipboard failed: %v", startOption, err)
		cleanupFailBeep()
		return
	}
	if clipOnly {
		noticeClipboardReady()
		log.Printf("review(%s): %d chars on the clipboard (clipboard mode)", startOption, len(edited))
		return
	}
	if err := sendCtrlVAfterRelease(); err != nil {
		log.Printf("review(%s): send Ctrl+V failed: %v", startOption, err)
		cleanupFailBeep()
		return
	}
	held.restoreAfterPaste()
	log.Printf("review(%s): applied %d chars", startOption, len(edited))
}

// edgeWhitespace returns the exact leading and trailing whitespace of s, so
// the cleaned text can be pasted back with the same spacing the selection had.
// (Whitespace here means anything unicode.IsSpace matches — the same set
// strings.TrimSpace removes — so the two operations line up exactly.)
func edgeWhitespace(s string) (leading, trailing string) {
	// Everything TrimLeftFunc removed from the front IS the leading whitespace.
	afterLead := strings.TrimLeftFunc(s, unicode.IsSpace)
	leading = s[:len(s)-len(afterLead)]
	// Same idea from the right, applied to the remainder so an all-whitespace
	// input isn't counted twice (it becomes all-leading, empty-trailing).
	core := strings.TrimRightFunc(afterLead, unicode.IsSpace)
	trailing = afterLead[len(core):]
	return leading, trailing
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
