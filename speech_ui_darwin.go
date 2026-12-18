//go:build darwin

// speech_ui_darwin.go: the "Speech" section at the top of Settings →
// Dictation on a Mac: choose Whisper server or Apple speech, see which
// engine is actually running, and get the plain warning when speech goes
// to Apple's servers. Below macOS 26 only a one-line note shows.
package main

import (
	"fyne.io/fyne/v2/widget"

	"github.com/TeeJS/lucidtype/internal/mac/speech"
)

const (
	engineWhisper = "Speech-to-text server"
	engineApple   = "Apple speech (on this Mac)"
)

type speechEngineUI struct {
	available   bool
	choice      *widget.Select
	status      *widget.Label
	warning     *widget.Label
	choiceRow   formRow
	statusRow   formRow
	warningRow  formRow
	noteRow     formRow
	whisperRows []formRow
	relayout    func()
}

// langRow is unused on the Mac: Apple speech uses the language too.
func newSpeechEngineUI(current Config, whisperRows []formRow, _ formRow, relayout func()) *speechEngineUI {
	u := &speechEngineUI{
		available:   appleSpeechAvailable(),
		status:      widget.NewLabel(""),
		warning:     widget.NewLabel(""),
		whisperRows: whisperRows,
		relayout:    relayout,
	}
	u.statusRow = row("Status:", u.status)
	u.warningRow = rightRow(u.warning)
	u.noteRow = rightRow(narrowHint("(Apple speech needs macOS 26 or newer. Until then, use a speech-to-text server.)"))

	u.choice = widget.NewSelect([]string{engineWhisper, engineApple}, func(string) { u.update() })
	u.choiceRow = row("Engine:", u.choice)
	if usesAppleSpeech(current) && u.available {
		u.choice.SetSelected(engineApple)
	} else {
		u.choice.SetSelected(engineWhisper)
	}

	speechMu.Lock()
	st := appleState
	speechListener = func(s speech.Status) { u.show(s) }
	speechMu.Unlock()
	u.show(st)
	u.update()
	return u
}

func (u *speechEngineUI) apple() bool { return u.available && u.choice.Selected == engineApple }

func (u *speechEngineUI) title() string { return "Speech" }

func (u *speechEngineUI) rows() []formRow {
	if !u.available {
		return []formRow{u.noteRow}
	}
	return []formRow{u.choiceRow, u.statusRow, u.warningRow}
}

// update shows the lines that fit the chosen engine.
func (u *speechEngineUI) update() {
	apple := u.apple()
	for _, r := range u.whisperRows {
		r.setVisible(!apple)
	}
	u.statusRow.setVisible(apple)
	u.refreshStatus()
	if u.relayout != nil {
		u.relayout()
	}
}

// refreshStatus shows the running helper's status, or "not running".
func (u *speechEngineUI) refreshStatus() {
	speechMu.Lock()
	st := appleState
	running := appleSrv != nil
	speechMu.Unlock()
	if !running {
		st = speech.Status{}
	}
	u.show(st)
}

// show renders a helper status: which engine is running, and whether the
// audio stays on this Mac. Runs on Fyne's thread.
func (u *speechEngineUI) show(st speech.Status) {
	apple := u.apple()
	u.warningRow.setVisible(apple && st.AppleServers)
	u.warning.SetText(wrapText(appleServersWarning, narrowHintWidth))
	if !apple {
		return
	}
	switch {
	case st.Error != "" && !st.Ready:
		u.status.SetText("Problem: " + st.Error)
	case !st.Running && !st.Ready:
		u.status.SetText("Not running yet (starts when you save)")
	case !st.Ready:
		u.status.SetText("Starting…")
	case st.AppleServers:
		u.status.SetText("Running, using Apple's servers")
	case st.Engine == speech.EngineSFSpeech:
		u.status.SetText("Running on this Mac (older Apple engine)")
	default:
		u.status.SetText("Running on this Mac")
	}
}

// apply writes the choice into the config being saved.
func (u *speechEngineUI) apply(next *Config) {
	if !u.available {
		return // leave whatever config.json says
	}
	if u.apple() {
		next.SpeechEngine = speechEngineApple
	} else {
		next.SpeechEngine = ""
	}
}

// validate: nothing to check before saving on the Mac.
func (u *speechEngineUI) validate() error { return nil }

// close stops listening for status changes (the window is gone).
func (u *speechEngineUI) close() {
	speechMu.Lock()
	speechListener = nil
	speechMu.Unlock()
}
