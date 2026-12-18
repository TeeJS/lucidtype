//go:build windows

// setup_windows.go: the setup window's platform steps (see ui_setup.go).
// The Mac's version (setup_darwin.go) offers Apple speech in the speech step
// and adds the microphone and paste-permission steps.
package main

import (
	"fmt"

	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

const (
	setupLocal  = "On this PC: download a speech model, no server needed"
	setupServer = "A speech-to-text server on my network"
)

// setupSpeechStep: speech on this PC, or a speech server. A new install with
// no server entered starts on "On this PC", so dictation works out of the box.
func setupSpeechStep(cfg Config) setupStep {
	server := newServerSetupStep(cfg)
	if len(speechEngineMissing()) > 0 {
		// lucidtype.exe without its engine files (copied out of the zip
		// alone): only the server can work.
		return server
	}
	labels := make([]string, len(speechModels))
	for i, m := range speechModels {
		labels[i] = m.Label
	}
	info := widget.NewLabel("")
	model := widget.NewSelect(labels, func(string) {})
	showInfo := func() {
		m := speechModels[max(model.SelectedIndex(), 0)]
		info.SetText(wrapText(fmt.Sprintf("%s. Uses about %d MB of memory while it's on. "+
			"The download starts when you press Next and carries on in the background; LucidType tells you when it's done.",
			m.Langs, m.MemoryMB), narrowHintWidth))
	}
	model.OnChanged = func(string) { showInfo() }
	model.SetSelectedIndex(indexOfModel(speechModelByID(cfg.SpeechModel).ID))
	localBox := container.NewVBox(form(row("Model:", model), rightRow(info)))

	serverBox := container.NewVBox(server.body)
	choice := widget.NewRadioGroup([]string{setupLocal, setupServer}, func(s string) {
		setShown(localBox, s == setupLocal)
		setShown(serverBox, s == setupServer)
		if setupRelayout != nil {
			setupRelayout()
		}
	})
	if usesLocalSpeech(cfg) || cfg.WhisperHost == "" {
		choice.SetSelected(setupLocal)
	} else {
		choice.SetSelected(setupServer)
	}
	return setupStep{
		title: "Speech to text",
		body: container.NewVBox(
			hint("What should turn your voice into text?"),
			choice, localBox, serverBox,
		),
		onShow: func() {
			if choice.Selected == setupServer && server.onShow != nil {
				server.onShow()
			}
		},
		onLeave: func(d *Config) error {
			if choice.Selected == setupLocal {
				m := speechModels[max(model.SelectedIndex(), 0)]
				d.SpeechEngine = speechEngineLocal
				d.SpeechModel = m.ID
				if !speechModelInstalled(speechModelsRoot(), m) {
					startSpeechDownload(m.ID, true)
				}
				return nil
			}
			if err := server.onLeave(d); err != nil {
				return err
			}
			d.SpeechEngine = ""
			return nil
		},
	}
}

// setupMicSteps: Windows needs no permission, so the mic gets its own step.
func setupMicSteps(cfg Config) []setupStep { return []setupStep{newMicSetupStep(cfg)} }

// setupPermissionSteps: Windows needs no permissions for the mic or pasting.
func setupPermissionSteps(cfg Config) []setupStep { return nil }
