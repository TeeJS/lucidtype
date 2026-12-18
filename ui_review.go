// ui_review.go: the review/editing window for cleanup & rewrite (and the end
// of "Dictate in LucidType"), built with Fyne.
//
// Instead of pasting the transformed text straight over the selection, both
// modes open this window: a selector row across the top (Cleanup /
// Professional / Concise / Confident / Custom), the ORIGINAL text read-only,
// the PROPOSED text editable, and Refine / Apply / Cancel. Picking a selector
// re-sends the ORIGINAL to the matching engine/prompt; Refine re-sends the
// CURRENT (edited) proposed text with the selected style; Apply hands the
// proposed text back to the caller to paste over the selection; Cancel leaves
// it untouched.
//
// The original pane shows the words the proposal changes or removes in bold
// red (word-level diff from diff.go). Pure ADDITIONS are invisible there by
// design — the original pane can only colour words that exist in the original.
//
// Threading: the caller's goroutine blocks in showReviewWindow until the
// window closes; the window itself lives on Fyne's thread. Transforms are
// network round-trips run on background goroutines; their results come back
// to Fyne's thread with fyne.Do, so the window never freezes.
package main

import (
	"log"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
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
// goroutine (the apply itself runs on Fyne's thread).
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

// reviewOptions is Cleanup followed by the rewrite styles (config.go).
var reviewOptions = func() []reviewOption {
	opts := []reviewOption{{"cleanup", "Cleanup"}}
	for _, st := range rewriteStyles {
		opts = append(opts, reviewOption{st.Key, st.Label})
	}
	return opts
}()

// reviewEntry is the editable "Proposed" box: a normal multi-line text box
// that also understands Ctrl+Enter (Apply) and Esc (Cancel).
//
// Why a custom type: while a text box has the keyboard focus, Fyne gives it
// every key and shortcut first, and a plain Entry silently swallows the ones
// it doesn't know. Overriding these two methods lets the box pass Ctrl+Enter
// and Esc on to the window's actions; every other key behaves as normal.
type reviewEntry struct {
	widget.Entry
	onApply, onCancel func()
}

func newReviewEntry() *reviewEntry {
	e := &reviewEntry{}
	e.MultiLine = true
	e.Wrapping = fyne.TextWrapWord
	e.ExtendBaseWidget(e)
	return e
}

// TypedShortcut catches Ctrl+Enter (both the main Enter and the keypad one).
func (e *reviewEntry) TypedShortcut(s fyne.Shortcut) {
	if isCtrlEnter(s) {
		if e.onApply != nil {
			e.onApply()
		}
		return
	}
	e.Entry.TypedShortcut(s)
}

// TypedKey catches Esc.
func (e *reviewEntry) TypedKey(k *fyne.KeyEvent) {
	if k.Name == fyne.KeyEscape {
		if e.onCancel != nil {
			e.onCancel()
		}
		return
	}
	e.Entry.TypedKey(k)
}

// isCtrlEnter reports whether a shortcut is Ctrl+Enter / Ctrl+keypad-Enter.
func isCtrlEnter(s fyne.Shortcut) bool {
	cs, ok := s.(*desktop.CustomShortcut)
	if !ok || (cs.KeyName != fyne.KeyReturn && cs.KeyName != fyne.KeyEnter) {
		return false
	}
	for _, m := range applyModifiers { // Ctrl; on a Mac also Cmd
		if cs.Modifier == m {
			return true
		}
	}
	return false
}

// diffSegments renders diff segments: words the proposal changes or removes
// in bold red (the theme's colorNameDiffRed), everything else plain.
func diffSegments(segs []diffSegment) []widget.RichTextSegment {
	out := make([]widget.RichTextSegment, 0, len(segs))
	for _, d := range segs {
		st := widget.RichTextStyleInline
		if d.changed {
			st.ColorName = colorNameDiffRed
			st.TextStyle = fyne.TextStyle{Bold: true}
		}
		out = append(out, &widget.TextSegment{Text: toLF(d.text), Style: st})
	}
	return out
}

// showReviewWindow opens the review window for `original`, with the selector
// matching `startOption` pre-selected and its transform kicked off
// immediately. `transform(option, text)` is the per-option LLM call, provided
// by the caller so this file stays engine-agnostic. Blocks until the window
// closes; returns whether the user applied and the final (possibly edited)
// text, with this OS's clipboard line endings. `src` is the app the text came
// from; on Apply it gets the focus back BEFORE this window closes (see
// handBackFocus in paster_<os>.go: macOS needs that order, Windows doesn't).
//
// Must NOT be called from Fyne's thread (it waits for the window to close).
func showReviewWindow(original, startOption string, transform func(option, text string) (string, error), src sourceApp) (applied bool, edited string) {
	if !reviewOpen.CompareAndSwap(false, true) {
		log.Print("review: window already open; ignoring duplicate request")
		return false, ""
	}
	defer reviewOpen.Store(false)

	type result struct {
		applied bool
		text    string
	}
	resCh := make(chan result, 1)
	fyne.Do(func() {
		buildReviewWindow(original, startOption, transform, src, func(ok bool, text string) { resCh <- result{ok, text} })
	})
	res := <-resCh
	if !res.applied {
		return false, ""
	}
	return true, platformEOL(res.text)
}

// buildReviewWindow creates and shows the window. finish is called exactly
// once, when the window goes away (Apply → true + text; anything else → false).
// Fyne thread only.
func buildReviewWindow(original, startOption string, transform func(option, text string) (string, error), src sourceApp, finish func(bool, string)) {
	w := fyneApp.NewWindow("LucidType — Review")

	customEnabled := strings.TrimSpace(currentConfig().RewritePromptCustom) != ""
	if startOption == "custom" && !customEnabled {
		startOption = "professional" // no custom prompt set; don't start there
	}

	// gen is the latest-wins guard: each transform bumps it; a result only
	// applies if its generation is still current. Touched only on Fyne's
	// thread. currentOption tracks the selected style so Refine can reuse it.
	gen := 0
	currentOption := startOption
	done := false // set once the window has finished (Apply/Cancel/X)

	statusLabel := widget.NewLabel("")
	// Errors get their own full-width row under the selector, cut off with
	// "…" if too long. A long error (e.g. a server's raw JSON) in the
	// status slot used to stretch the window so wide that Apply and Cancel
	// went off-screen. The full text is in the debug log.
	errLabel := widget.NewLabel("")
	errLabel.Truncation = fyne.TextTruncateEllipsis
	errLabel.Importance = widget.DangerImportance
	// An error fixed in Settings (time limit, AI not set up or not
	// installed) gets a button that opens the right tab (ai_errors.go).
	errBtn := widget.NewButton("", nil)
	errRow := container.NewBorder(nil, nil, nil, errBtn, errLabel)
	errRow.Hide()
	// A notice about a result that worked, but not as set up (see
	// transform_notice.go): one line, with a button that opens the setting.
	noteLabel := widget.NewLabel("")
	noteLabel.Truncation = fyne.TextTruncateEllipsis
	noteBtn := widget.NewButton("", nil)
	noteRow := container.NewBorder(nil, nil, nil, noteBtn, noteLabel)
	noteRow.Hide()
	origText := widget.NewRichText(diffSegments([]diffSegment{{text: original}})...)
	origText.Wrapping = fyne.TextWrapWord
	origScroll := container.NewVScroll(origText)
	proposed := newReviewEntry()

	var applyBtn, refineBtn *widget.Button

	// finishWith closes the window and reports the outcome, once.
	finishWith := func(ok bool, text string) {
		if done {
			return
		}
		done = true
		reviewApplyMu.Lock()
		reviewApplyFn = nil
		reviewApplyMu.Unlock()
		setTransformNoticeSink(nil)
		if ok {
			// Give the source app the focus while this window is still
			// active (a no-op on Windows; required on macOS).
			handBackFocus(src)
		}
		w.Close()
		finish(ok, text)
	}
	doApply := func() {
		// Same guard as the button: only when a result is ready (not mid-
		// transform) and the proposal isn't empty, so an early Ctrl+Enter or
		// hotkey press can't apply an empty proposal and lose the text.
		if applyBtn.Disabled() || strings.TrimSpace(proposed.Text) == "" {
			return
		}
		finishWith(true, proposed.Text)
	}
	doCancel := func() { finishWith(false, "") }
	proposed.onApply = doApply
	proposed.onCancel = doCancel

	// setBusy locks out Apply/Refine while a transform is running.
	setBusy := func(busy bool) {
		if busy {
			applyBtn.Disable()
			refineBtn.Disable()
		} else {
			applyBtn.Enable()
			refineBtn.Enable()
		}
	}

	// runTransform (Fyne thread): async transform of `text` with `option`,
	// refreshing the proposed box when it lands.
	runTransform := func(option, text string) {
		currentOption = option
		gen++
		g := gen
		statusLabel.SetText("Working…")
		errRow.Hide()
		if noteRow.Visible() {
			noteRow.Hide()
			w.Content().Refresh()
		}
		setBusy(true)
		go func() {
			out, err := transform(option, text)
			fyne.Do(func() {
				if done || g != gen {
					return // window closed, or a newer request superseded this
				}
				if err != nil {
					log.Printf("review: transform(%s) failed: %v", option, err)
					statusLabel.SetText("Error")
					errLabel.SetText(err.Error())
					if tab, button, ok := settingsLink(err); ok {
						errBtn.SetText(button)
						// failureOpenTabFn = openSettingsOnTab (see the note
						// on noteBtn below about the initialization cycle).
						errBtn.OnTapped = func() { failureOpenTabFn(tab) }
						errBtn.Show()
					} else {
						errBtn.Hide()
					}
					errRow.Show()
					w.Content().Refresh()
					// leave the previous proposed text in place
				} else {
					proposed.SetText(toLF(out))
					// Recolour the original: words this proposal changes or
					// removes turn bold red. Always diffed against the
					// ORIGINAL (that's what the paste will replace), even when
					// the transform input was Refine's edited text.
					origText.Segments = diffSegments(diffOriginal(original, out))
					origText.Refresh()
					statusLabel.SetText("Ready")
					// Park the keyboard focus in the proposed box, so
					// Ctrl+Enter applies (and typing edits) without a click.
					w.Canvas().Focus(proposed)
				}
				setBusy(false)
			})
		}()
	}

	// The selector row. Each option is its own one-item radio group so a
	// single option (Custom, when no custom prompt is set) can be greyed out
	// — a Fyne radio group can only disable all its options at once. We keep
	// exactly one ticked by hand.
	radios := map[string]*widget.RadioGroup{}
	var radioRow []fyne.CanvasObject
	suppress := false // true while we tick/untick radios in code
	selectOnly := func(value string) {
		suppress = true
		for _, opt := range reviewOptions {
			if opt.value == value {
				radios[opt.value].SetSelected(opt.label)
			} else {
				radios[opt.value].SetSelected("")
			}
		}
		suppress = false
	}
	for _, opt := range reviewOptions {
		opt := opt
		if opt.value == "custom" && !customEnabled {
			opt.label = customNoPromptLabel // say why it's greyed out
		}
		rg := widget.NewRadioGroup([]string{opt.label}, func(string) {
			if suppress {
				return
			}
			// Clicking an option — even the one already ticked, which Fyne
			// reports as un-ticking it — (re)runs that style on the original.
			selectOnly(opt.value)
			runTransform(opt.value, original)
		})
		if opt.value == "custom" && !customEnabled {
			rg.Disable()
		}
		radios[opt.value] = rg
		radioRow = append(radioRow, rg)
	}

	refineBtn = widget.NewButton("Refine", func() { runTransform(currentOption, proposed.Text) })
	applyBtn = widget.NewButton(applyButtonLabel, doApply)
	applyBtn.Importance = widget.HighImportance
	cancelBtn := widget.NewButton("Cancel (Esc)", doCancel)

	top := container.NewVBox(
		container.NewBorder(nil, nil, nil, statusLabel, container.NewHBox(radioRow...)),
		errRow,
		noteRow,
	)
	origPane := container.NewBorder(widget.NewLabel("Original (read-only — bold red = changed by the proposal):"), nil, nil, nil, origScroll)
	propPane := container.NewBorder(widget.NewLabel("Proposed (editable — changes when you pick a selector above):"), nil, nil, nil, proposed)
	buttons := container.NewHBox(layout.NewSpacer(), refineBtn, applyBtn, cancelBtn)
	w.SetContent(container.NewBorder(top, buttons, nil, nil, container.NewGridWithRows(2, origPane, propPane)))

	// Ctrl+Enter / Esc when the proposed box does NOT have the focus (Fyne
	// sends keys to the window only when no text box takes them first).
	for _, k := range []fyne.KeyName{fyne.KeyReturn, fyne.KeyEnter} {
		for _, m := range applyModifiers {
			w.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: k, Modifier: m}, func(fyne.Shortcut) { doApply() })
		}
	}
	w.Canvas().SetOnTypedKey(func(k *fyne.KeyEvent) {
		if k.Name == fyne.KeyEscape {
			doCancel()
		}
	})
	// Closing with the X = Cancel.
	w.SetCloseIntercept(doCancel)

	// Notices from the AI while this window is open show in noteRow. Set up
	// before the first transform starts, so none can be missed.
	setTransformNoticeSink(func(n transformNotice) {
		fyne.Do(func() {
			if done {
				return
			}
			// Only a notice about the AI whose result is on show. (Cleanup
			// and the styles can use different AIs; a late notice from the
			// one the user just switched away from would be confusing.)
			if n.Tab != settingsTabForOption(currentOption) {
				return
			}
			log.Printf("review: notice: %s", n.Text)
			noteLabel.SetText(n.Text)
			noteBtn.SetText(n.Button)
			// failureOpenTabFn is openSettingsOnTab, reached through the
			// variable failures.go sets at start-up: naming the function
			// here directly makes Go report an initialization cycle
			// (hotkeys -> this window -> Settings -> hotkeys).
			noteBtn.OnTapped = func() { failureOpenTabFn(n.Tab) }
			noteRow.Show()
			// Make room for the new line now (the real window would do it
			// on its next frame; the test window never would).
			w.Content().Refresh()
		})
	})

	// Pre-select the starting option and kick off its transform.
	checked := startOption
	if radios[checked] == nil {
		checked = "cleanup"
	}
	selectOnly(checked)
	runTransform(checked, original)

	// Expose Apply to external triggers (the dictation hotkey) while the
	// window is open. doApply carries the same ready/non-empty guard as the
	// button, so an early press during "Working…" is a harmless no-op.
	reviewApplyMu.Lock()
	reviewApplyFn = func() { fyne.Do(doApply) }
	reviewApplyMu.Unlock()

	w.Resize(fyne.NewSize(720, 560))
	w.CenterOnScreen()
	w.Show()
	// A global hotkey leaves the source app in front, so pull the window
	// over it (platform seam) and put the focus in the proposed box.
	raiseWindow(w)
	w.Canvas().Focus(proposed)

	// Scroll the two panes together, so the line you're reading in one is the
	// line you see in the other.
	linkScrolls(origScroll, entryScroller(&proposed.Entry))
}

// linkScrolls keeps two scroll areas at the same vertical position: whichever
// one the user scrolls (wheel, scrollbar, arrow keys, typing), the other
// follows. Both boxes use the same font, so the same offset means the same
// line. A box can't scroll past its own end, so a shorter box simply stops at
// its bottom.
func linkScrolls(a, b *container.Scroll) {
	if a == nil || b == nil {
		log.Print("review: scroll sync unavailable; panes scroll independently")
		return
	}
	syncing := false // stops the follower's own scroll event bouncing back
	follow := func(to *container.Scroll) func(fyne.Position) {
		return func(p fyne.Position) {
			if syncing {
				return
			}
			syncing = true
			to.ScrollToOffset(fyne.NewPos(to.Offset.X, p.Y))
			syncing = false
		}
	}
	a.OnScrolled = follow(b)
	b.OnScrolled = follow(a)
}

// entryScroller returns the scroll area INSIDE a multi-line Entry, or nil.
//
// Fyne keeps that scroll area private (the unexported field "scroll"), but we
// need its position to scroll the two review panes together. We read the
// field with reflection. It is a *container.Scroll (container.Scroll is an
// alias of the internal type), created when the Entry is first drawn, so call
// this after the window's content is set. If a future Fyne version renames or
// changes the field, this returns nil and the panes just scroll separately —
// nothing breaks. Checked against Fyne v2.8.4.
func entryScroller(e *widget.Entry) *container.Scroll {
	f := reflect.ValueOf(e).Elem().FieldByName("scroll")
	if !f.IsValid() || f.Kind() != reflect.Pointer {
		return nil
	}
	v := reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
	if v.IsNil() {
		return nil
	}
	sc, _ := v.Interface().(*container.Scroll)
	return sc
}
