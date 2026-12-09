// review.go: the review/editing window for cleanup & rewrite.
//
// Instead of pasting the transformed text straight over the selection, both
// modes open this modal window: a selector row across the top (Cleanup /
// Professional / Concise / Confident / Custom), the ORIGINAL text read-only,
// the PROPOSED text editable, and Refine / Apply / Cancel. Picking a selector
// re-sends the ORIGINAL to the matching engine/prompt; Refine re-sends the
// CURRENT (edited) proposed text with the selected style; Apply pastes the
// proposed text over the selection; Cancel leaves it untouched.
//
// Threading mirrors settings.go: the window runs on its own goroutine with
// runtime.LockOSThread. Transforms are network round-trips run on a background
// goroutine; results post back to the GUI thread via dlg.Synchronize (same
// pattern as the settings mic-level meter) so the modal loop never blocks.
package main

import (
	"log"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
	"github.com/lxn/win"
)

// reviewOpen guards against more than one review window at a time (replaceBusy
// in cleanup.go already prevents concurrent triggers; this is defense-in-depth).
var reviewOpen atomic.Bool

// reviewApplyFn lets an external trigger Apply the open review window without a
// click. It's set while a review window is open and nil otherwise (guarded by
// reviewApplyMu). The continuous-dictation flow uses it so the SAME dictation
// hotkey drives every stage — start → finish → apply — instead of a press
// during review starting a competing dictation session.
var (
	reviewApplyMu sync.Mutex
	reviewApplyFn func()
)

// requestReviewApply triggers Apply on the open review window, if one is open.
// Returns true if there was a window to receive it. Safe to call from any
// goroutine (the apply itself is marshaled onto the GUI thread).
func requestReviewApply() bool {
	reviewApplyMu.Lock()
	fn := reviewApplyFn
	reviewApplyMu.Unlock()
	if fn == nil {
		return false
	}
	fn()
	return true
}

// reviewOption pairs a selector's config value with its button label.
type reviewOption struct{ value, label string }

var reviewOptions = []reviewOption{
	{"cleanup", "Cleanup"},
	{"professional", "Professional"},
	{"concise", "Concise"},
	{"confident", "Confident"},
	{"custom", "Custom"},
}

// toCRLF normalizes line endings to \r\n. Windows EDIT controls (walk's
// TextEdit) only render line breaks on \r\n; a lone \n runs the text together
// on screen. Collapse any existing \r\n to \n first so we never double to \r\r\n.
func toCRLF(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
}

// showReviewWindow opens the modal review window for `original`, with the
// selector matching `startOption` pre-checked and its transform kicked off
// immediately. `transform(option, text)` is the per-option LLM call, provided
// by the caller so this file stays engine-agnostic. Blocks until the window
// closes; returns whether the user applied and the final (possibly edited) text.
func showReviewWindow(original, startOption string, transform func(option, text string) (string, error)) (applied bool, edited string) {
	if !reviewOpen.CompareAndSwap(false, true) {
		log.Print("review: window already open; ignoring duplicate request")
		return false, ""
	}

	done := make(chan struct{})
	go func() {
		defer reviewOpen.Store(false)
		// walk windows must be created and pumped on the same OS-locked thread.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)

		var dlg *walk.Dialog
		var origHost *walk.Composite
		var proposedEdit *walk.TextEdit
		var applyBtn, refineBtn, cancelBtn *walk.PushButton
		var statusLabel *walk.Label

		// setOriginal renders the original text (split into diff segments)
		// into the original box. Assigned after the dialog is created: a
		// RichEdit renders the changed words dark red; if RichEdit creation
		// fails we fall back to a plain read-only TextEdit (no colors, but
		// the review gate still works).
		var setOriginal func([]diffSegment)

		customEnabled := strings.TrimSpace(currentConfig().RewritePromptCustom) != ""
		if startOption == "custom" && !customEnabled {
			startOption = "professional" // no custom prompt set; don't start there
		}

		// gen is the latest-wins guard: each transform bumps it; a result only
		// applies if its generation is still current. Touched only on the GUI
		// thread (here + the Synchronize callback). currentOption tracks the
		// selected style so Refine can reuse it.
		gen := 0
		currentOption := startOption

		// setBusy locks out Apply/Refine while a transform is running.
		setBusy := func(busy bool) {
			applyBtn.SetEnabled(!busy)
			refineBtn.SetEnabled(!busy)
		}

		// runTransform (GUI thread): async transform of `text` with `option`,
		// refreshing the proposed box when it lands.
		runTransform := func(option, text string) {
			currentOption = option
			gen++
			g := gen
			statusLabel.SetText("Working…")
			setBusy(true)
			go func() {
				out, err := transform(option, text)
				dlg.Synchronize(func() {
					if g != gen {
						return // a newer request superseded this result
					}
					if err != nil {
						statusLabel.SetText("Error: " + err.Error())
						// leave the previous proposed text in place
					} else {
						proposedEdit.SetText(toCRLF(out))
						// Recolor the original: words this proposal changes
						// or removes turn dark red. Always diffed against the
						// ORIGINAL (that's what the paste will replace), even
						// when the transform input was Refine's edited text.
						if setOriginal != nil {
							setOriginal(diffOriginal(original, out))
						}
						statusLabel.SetText("Ready")
						// Put focus in the proposed box so Ctrl+Enter applies
						// without first clicking in. The modal dialog's message
						// loop swallows Enter for non-edit controls (radios,
						// buttons), so the Ctrl+Enter handler only fires when the
						// edit box has focus — which is right here, when the
						// result is ready and the user would hit it.
						proposedEdit.SetFocus()
					}
					setBusy(false)
				})
			}()
		}

		doApply := func() {
			applied = true
			edited = proposedEdit.Text()
			dlg.Accept()
		}

		// Ctrl+Enter applies. walk doesn't bubble key events to the dialog, so we
		// attach this to EVERY control — it fires no matter which one has focus.
		onKey := func(key walk.Key) {
			if key == walk.KeyReturn && walk.ControlDown() {
				doApply()
			}
		}

		// Build the selector radios (siblings → auto-grouped, one at a time).
		radioTargets := make(map[string]**walk.RadioButton, len(reviewOptions))
		var radioWidgets []Widget
		for _, opt := range reviewOptions {
			opt := opt // capture for the OnClicked closure
			target := new(*walk.RadioButton)
			radioTargets[opt.value] = target
			enabled := true
			if opt.value == "custom" {
				enabled = customEnabled
			}
			radioWidgets = append(radioWidgets, RadioButton{
				AssignTo:  target,
				Text:      opt.label,
				Enabled:   enabled,
				OnKeyDown: onKey,
				OnClicked: func() { runTransform(opt.value, original) },
			})
		}

		err := (Dialog{
			AssignTo:     &dlg,
			Title:        "LucidType — Review",
			MinSize:      Size{Width: 560, Height: 480},
			Layout:       VBox{},
			CancelButton: &cancelBtn,
			Children: []Widget{
				Composite{
					Layout:   HBox{MarginsZero: true},
					Children: append(radioWidgets, HSpacer{}, Label{AssignTo: &statusLabel, Text: ""}),
				},
				Label{Text: "Original (read-only — bold red = changed by the proposal):"},
				// Placeholder host for the original box. The RichEdit that
				// shows the colored diff isn't a declarative widget (walk
				// doesn't wrap RichEdit), so we create it programmatically
				// into this composite right after the dialog is built.
				Composite{AssignTo: &origHost, Layout: VBox{MarginsZero: true}, MinSize: Size{Height: 120}},
				Label{Text: "Proposed (editable — changes when you pick a selector above):"},
				TextEdit{AssignTo: &proposedEdit, VScroll: true, MinSize: Size{Height: 160}, OnKeyDown: onKey},
				Composite{
					Layout: HBox{},
					Children: []Widget{
						HSpacer{},
						PushButton{AssignTo: &refineBtn, Text: "Refine", OnKeyDown: onKey, OnClicked: func() { runTransform(currentOption, proposedEdit.Text()) }},
						PushButton{AssignTo: &applyBtn, Text: "Apply (Ctrl+Enter)", OnKeyDown: onKey, OnClicked: doApply},
						PushButton{AssignTo: &cancelBtn, Text: "Cancel (Esc)", OnKeyDown: onKey, OnClicked: func() { dlg.Cancel() }},
					},
				},
			},
		}).Create(nil)
		if err != nil {
			log.Printf("review: dialog create failed: %v", err)
			return
		}

		// Fill the placeholder with the original box: a RichEdit when
		// available (colored diff), else a plain TextEdit (plain text). Both
		// get the Ctrl+Enter handler via walk's KeyDown event.
		var origHWND win.HWND // for scroll sync (scrollsync.go)
		if rtb, rtbErr := newRichTextBox(origHost); rtbErr == nil {
			origHWND = rtb.Handle()
			rtb.SetFont(dlg.Font()) // RichEdit defaults to an old serif font
			rtb.KeyDown().Attach(onKey)
			setOriginal = rtb.SetSegments
		} else {
			log.Printf("review: RichEdit unavailable (%v); showing original without diff colors", rtbErr)
			if te, teErr := walk.NewTextEdit(origHost); teErr == nil {
				origHWND = te.Handle()
				te.SetReadOnly(true)
				te.KeyDown().Attach(onKey)
				setOriginal = func(segs []diffSegment) {
					var b strings.Builder
					for _, s := range segs {
						b.WriteString(s.text)
					}
					te.SetText(toCRLF(b.String()))
				}
			}
		}
		if setOriginal != nil {
			// Show the original plain immediately; colors arrive with the
			// first transform result.
			setOriginal([]diffSegment{{text: original}})
		}

		// Pre-check the starting selector (programmatic SetChecked does NOT fire
		// OnClicked).
		checked := startOption
		if radioTargets[checked] == nil {
			checked = "cleanup"
		}
		if t := radioTargets[checked]; t != nil && *t != nil {
			(*t).SetChecked(true)
		}

		runTransform(checked, original)

		// Pop the window in front of the source app and focus the proposed box.
		// A global hotkey leaves the source app foreground, so the window opens
		// behind it. We delay briefly so Run()'s message loop is actually
		// pumping (an earlier attempt that ran before show didn't take), then
		// Synchronize the z-order + focus changes onto the GUI thread.
		go func() {
			time.Sleep(60 * time.Millisecond)
			dlg.Synchronize(func() {
				hwnd := uintptr(dlg.Handle())
				bringToFront(hwnd)    // z-order to top (no foreground rights needed)
				forceForeground(hwnd) // keyboard focus
				proposedEdit.SetFocus()
			})
		}()

		// Expose Apply to external triggers (the dictation hotkey) while the
		// window is open; doApply runs on the GUI thread via Synchronize. Guard
		// it the same way the Apply button is guarded — only when a result is
		// ready (applyBtn enabled = not mid-transform) and the proposed text is
		// non-empty — so an over-eager press during "Working…" can't apply an
		// empty proposal and lose the text. An early press is then a harmless
		// no-op; press again once it's ready.
		reviewApplyMu.Lock()
		reviewApplyFn = func() {
			dlg.Synchronize(func() {
				if applyBtn.Enabled() && strings.TrimSpace(proposedEdit.Text()) != "" {
					doApply()
				}
			})
		}
		reviewApplyMu.Unlock()

		scrollDone := make(chan struct{})
		startScrollSync(dlg, origHWND, proposedEdit.Handle(), scrollDone)
		dlg.Run()
		close(scrollDone)

		reviewApplyMu.Lock()
		reviewApplyFn = nil
		reviewApplyMu.Unlock()
	}()

	<-done
	return applied, edited
}
