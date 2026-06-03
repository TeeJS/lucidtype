// review.go: the review/editing window for cleanup & rewrite.
//
// Instead of pasting the transformed text straight over the selection, both
// modes now open this modal window: a selector row across the top (Cleanup /
// Professional / Concise / Confident / Custom), the ORIGINAL text read-only,
// the PROPOSED text editable, and Apply / Cancel. Picking a selector re-sends
// the ORIGINAL text to the matching engine/prompt and refreshes the proposed
// text; Apply pastes whatever is in the (edited) proposed box over the
// selection; Cancel leaves the selection untouched.
//
// Threading mirrors settings.go: the window runs on its own goroutine with
// runtime.LockOSThread (walk windows are owned by their creating OS thread).
// Transforms are network round-trips, so they run on a background goroutine
// and post results back to the GUI thread via dlg.Synchronize — never blocking
// the modal loop (same pattern as the settings mic-level meter).
package main

import (
	"log"
	"runtime"
	"strings"
	"sync/atomic"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

// reviewOpen guards against more than one review window at a time. (replaceBusy
// in cleanup.go already prevents concurrent triggers; this is defense-in-depth.)
var reviewOpen atomic.Bool

// reviewOption pairs a selector's config value with its button label.
type reviewOption struct{ value, label string }

var reviewOptions = []reviewOption{
	{"cleanup", "Cleanup"},
	{"professional", "Professional"},
	{"concise", "Concise"},
	{"confident", "Confident"},
	{"custom", "Custom"},
}

// showReviewWindow opens the modal review window for `original`, with the
// selector matching `startOption` pre-checked and its transform kicked off
// immediately. `transform` turns a selector value into transformed text (the
// per-option LLM call, provided by the caller so this file stays engine-
// agnostic). Blocks until the window closes; returns whether the user applied
// and the final (possibly edited) text.
func showReviewWindow(original, startOption string, transform func(option string) (string, error)) (applied bool, edited string) {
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
		var proposedEdit *walk.TextEdit
		var applyBtn, cancelBtn *walk.PushButton
		var statusLabel *walk.Label

		customEnabled := strings.TrimSpace(currentConfig().RewritePromptCustom) != ""
		if startOption == "custom" && !customEnabled {
			startOption = "professional" // no custom prompt set; don't start there
		}

		// gen is the latest-wins guard: each transform request bumps it, and a
		// result only applies if its generation is still current. Touched only
		// on the GUI thread (here + inside the Synchronize callback) — no lock.
		gen := 0

		// runTransform (GUI thread) starts an async transform of the ORIGINAL
		// text with `option` and refreshes the proposed box when it lands.
		runTransform := func(option string) {
			gen++
			g := gen
			statusLabel.SetText("Working…")
			applyBtn.SetEnabled(false)
			go func() {
				out, err := transform(option)
				dlg.Synchronize(func() {
					if g != gen {
						return // a newer selection superseded this result
					}
					if err != nil {
						statusLabel.SetText("Error: " + err.Error())
						// leave the previous proposed text in place
					} else {
						proposedEdit.SetText(out)
						statusLabel.SetText("Ready")
					}
					applyBtn.SetEnabled(true)
				})
			}()
		}

		// doApply captures the current proposed text and closes with applied=true.
		doApply := func() {
			applied = true
			edited = proposedEdit.Text()
			dlg.Accept()
		}

		// Build the selector radios (siblings → auto-grouped, one checked at a
		// time). AssignTo fills each target during Create(); we keep the targets
		// so we can pre-check the starting option afterward.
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
				OnClicked: func() { runTransform(opt.value) },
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
				Label{Text: "Original (read-only):"},
				TextEdit{Text: original, ReadOnly: true, VScroll: true, MinSize: Size{Height: 120}},
				Label{Text: "Proposed (editable — changes when you pick a selector above):"},
				TextEdit{
					AssignTo: &proposedEdit,
					VScroll:  true,
					MinSize:  Size{Height: 160},
					OnKeyDown: func(key walk.Key) {
						if key == walk.KeyReturn && walk.ControlDown() {
							doApply()
						}
					},
				},
				Composite{
					Layout: HBox{},
					Children: []Widget{
						HSpacer{},
						PushButton{AssignTo: &applyBtn, Text: "Apply (Ctrl+Enter)", OnClicked: doApply},
						PushButton{AssignTo: &cancelBtn, Text: "Cancel (Esc)", OnClicked: func() { dlg.Cancel() }},
					},
				},
			},
		}).Create(nil)
		if err != nil {
			log.Printf("review: dialog create failed: %v", err)
			return
		}

		// Pre-check the starting selector (programmatic SetChecked does NOT fire
		// OnClicked), then kick off its transform once.
		checked := startOption
		if radioTargets[checked] == nil {
			checked = "cleanup"
		}
		if t := radioTargets[checked]; t != nil && *t != nil {
			(*t).SetChecked(true)
		}
		runTransform(checked)

		dlg.Run()
	}()

	<-done
	return applied, edited
}
