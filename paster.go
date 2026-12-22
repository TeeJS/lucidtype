// paster.go: write transcribed text into whatever window has focus, by
// staging the text on the clipboard and synthesizing Ctrl+V.
//
// Why clipboard-then-Ctrl+V instead of typing characters one at a time via
// SendInput per character:
//
//   1. It's an order of magnitude faster — pasting a 50-word transcript
//      finishes in microseconds; typing it character-by-character lands
//      one keystroke per ~10ms, taking a couple of seconds visibly.
//   2. EDR products often flag rapid synthetic keystroke streams
//      as keylogger-adjacent behavior. A single Ctrl+V looks the same as
//      a human pasting — virtually no EDR alerts on Ctrl+V alone.
//   3. Most applications handle paste from clipboard far more reliably
//      than they handle synthetic per-character input (the latter trips
//      up rich-text editors, web inputs with autocomplete, etc.).
//
// The trade is that we have to touch the user's clipboard. By default we
// leave the transcript on it (the reliable choice — see Paste for why).
// Optionally (the RestoreClipboard config option) we save the prior clipboard
// text first and put it back after pasting. Non-text clipboard contents
// (images, files) aren't preserved either way — enumerating all clipboard
// formats isn't worth the complexity for a dictation tool. Documented limitation.
//
// The OS-specific halves (clipboard access, the synthetic Ctrl+V / Cmd+V,
// and finding/refocusing the source app) live in paster_windows.go and
// paster_darwin.go; Paste and readClipboardTextWait below are the same on both.

package main

import (
	"fmt"
	"strings"
	"time"
)

// Paste places text on the clipboard and sends Ctrl+V to whatever window has
// keyboard focus. By default it then LEAVES the transcript on the clipboard;
// only if the RestoreClipboard config option is on does it put the user's
// prior clipboard text back afterward.
//
// Why default to not restoring: restoring means "write transcript → paste →
// write the old text back," and on machines with clipboard-monitoring/DLP
// software (or any slow clipboard handoff) that final write can race the
// target app's paste — so the OLD clipboard lands instead of the transcript.
// We confirmed exactly that on a corporate machine. Leaving the transcript on
// the clipboard sidesteps the race completely, at the cost of clobbering
// whatever the user had copied. Restoring is opt-in for fast machines where
// preserving the clipboard matters more than the small risk.
//
// Errors are reported but the function makes best-effort progress.
func Paste(text string) error { return pasteWith(text, sendCtrlV) }

// pasteWith is Paste with the keystroke chosen by the caller: a one-off paste
// right after a keypress uses sendCtrlVAfterRelease.
func pasteWith(text string, send func() error) error {
	if text == "" {
		return nil // nothing to paste
	}

	restore := currentConfig().RestoreClipboard

	// Only snapshot the old clipboard if we actually intend to put it back.
	var saved string
	var savedOK bool
	if restore {
		saved, savedOK = readClipboardText()
	}

	// Put our text on the clipboard.
	if err := writeClipboardText(platformEOL(text)); err != nil {
		return fmt.Errorf("set clipboard: %w", err)
	}

	// Synthesize Ctrl+V. The target app pastes from the clipboard exactly as
	// if the user had pressed Ctrl+V themselves.
	if err := send(); err != nil {
		return fmt.Errorf("send Ctrl+V: %w", err)
	}

	if !restore {
		// Reliable path: leave the transcript on the clipboard and return.
		// We never change the clipboard out from under the target, so there's
		// nothing for its paste to race against.
		return nil
	}

	// Restore path: give the target a moment to consume the paste before we
	// overwrite the clipboard with the saved text. This sleep is the race
	// window the default path avoids entirely.
	time.Sleep(80 * time.Millisecond)
	if savedOK {
		if err := writeClipboardText(saved); err != nil {
			return fmt.Errorf("restore clipboard: %w", err)
		}
	} else {
		_ = emptyClipboard()
	}
	return nil
}

// readClipboardTextWait is readClipboardText with a short retry, for the
// moment right after a copy.
//
// Why: the clipboard's sequence number ticks over when the copying app
// calls EmptyClipboard, BEFORE it has put its text on. Our copy check
// (waitClipboardChanged) can therefore see "changed" while the text isn't
// there yet, or while the app still has the clipboard open. Measured on
// Windows 11 Notepad: an immediate read failed 7 times out of 9. So keep
// retrying for up to `timeout` until real, non-blank text appears.
func readClipboardTextWait(timeout time.Duration) (string, bool) {
	deadline := time.Now().Add(timeout)
	for {
		if s, ok := readClipboardText(); ok && strings.TrimSpace(s) != "" {
			return s, true
		}
		if time.Now().After(deadline) {
			return "", false
		}
		time.Sleep(20 * time.Millisecond)
	}
}
