// cli_setup.go: the install steps shown under the AI picker for the three
// plan-based AIs (Claude, ChatGPT/Codex, Copilot). Wording approved by T.J.
// 2026-12-09 (#440/#442/#450): step-by-step, a [Copy] button for the
// command, and a "skip if already installed" line.
//
// The steps themselves are per platform (PowerShell on Windows, Terminal on
// the Mac): see cliSetupSteps in cli_setup_windows.go / cli_setup_darwin.go.
package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// cliStep is one numbered step. Copy, if set, is a command shown with a
// [Copy] button next to it.
type cliStep struct {
	Text string
	Copy string
}

// cliSetup is everything shown for one AI.
type cliSetup struct {
	Lead  string // "Uses your … plan. No API key needed."
	Tool  string // the program's name, for the skip line: "Claude Code"
	Steps []cliStep
}

// cliSetupContent builds the on-screen steps, or nil when the AI needs none.
func cliSetupContent(backend string) fyne.CanvasObject {
	s, ok := cliSetupSteps(backend)
	if !ok {
		return nil
	}
	// Word-wrapping labels fill the available width; lead + skip line share
	// one label so the list stays short enough to fit without scrolling.
	para := func(t string, mono bool) *widget.Label {
		l := widget.NewLabelWithStyle(t, fyne.TextAlignLeading, fyne.TextStyle{Monospace: mono})
		l.Wrapping = fyne.TextWrapWord
		return l
	}
	box := container.NewVBox(para(s.Lead+" Skip these steps if "+s.Tool+
		" is already installed and signed in on this computer. Otherwise, one-time setup:", false))
	for _, st := range s.Steps {
		box.Add(para(st.Text, false))
		if st.Copy != "" {
			cmd := st.Copy
			btn := widget.NewButton("Copy", nil)
			btn.OnTapped = func() {
				fyne.CurrentApp().Clipboard().SetContent(cmd)
				btn.SetText("Copied")
			}
			box.Add(container.NewBorder(nil, nil, btn, nil, para(cmd, true)))
		}
	}
	return box
}
