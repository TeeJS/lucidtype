//go:build darwin

package main

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/TeeJS/lucidtype/internal/mac/paste"
)

// setupContentWidth is the room a step has inside the 680-wide setup window
// (ui_setup.go). Measured with Fyne v2.8.4's theme: the padded scroll area
// and border take 26 px, the window's own padding 8 px.
const setupContentWidth = 680 - 26 - 8

// TestMacSetupStepsFitWindow: no Mac step, in any state, may be wider than
// the setup window. A wider step makes Fyne grow the window and pushes the
// Back/Next buttons off screen (T.J., 2026-12-09: "the window size should
// stay static").
func TestMacSetupStepsFitWindow(t *testing.T) {
	test.NewTempApp(t)
	// Clicking the radios must not save anything to the real config.
	saved := savePasteMethodFn
	savePasteMethodFn = func(string) {}
	t.Cleanup(func() { savePasteMethodFn = saved })
	cfg := DefaultConfig()
	steps := append([]setupStep{setupSpeechStep(cfg)}, setupPermissionSteps(cfg)...)
	for _, s := range steps {
		// Try every choice of every radio group in the step.
		var radios []*widget.RadioGroup
		var walk func(o fyne.CanvasObject)
		walk = func(o fyne.CanvasObject) {
			if r, ok := o.(*widget.RadioGroup); ok {
				radios = append(radios, r)
			}
			if c, ok := o.(*fyne.Container); ok {
				for _, k := range c.Objects {
					walk(k)
				}
			}
		}
		walk(s.body)
		check := func(state string) {
			if w := s.body.MinSize().Width; w > setupContentWidth {
				t.Errorf("step %q (%s) is %.0f wide; the window has %d", s.title, state, w, setupContentWidth)
			}
		}
		check("as opened")
		for _, r := range radios {
			for _, opt := range r.Options {
				r.SetSelected(opt)
				check(opt)
			}
		}
	}
	// The longest status lines the steps can show.
	for _, txt := range []string{
		wrapText(keystrokeHowTo(paste.NotGranted, true), hintWidth),
		wrapText("Limited: "+keystrokeHowTo(paste.ChosenAppsOnly, true), hintWidth),
		wrapText("In System Settings, switch LucidType ON. Not in the list? Drag LucidType from the Finder window into the list, then switch it on.", hintWidth),
		wrapText(pasteMethodNote(pasteClipboard), hintWidth),
		wrapText("Clipboard only: when you let go, your words go on the clipboard. Click in the box and press ⌘V to paste them.", hintWidth),
	} {
		if w := widget.NewLabel(txt).MinSize().Width; w > setupContentWidth {
			t.Errorf("status line is %.0f wide; the window has %d: %q", w, setupContentWidth, txt)
		}
	}
}
