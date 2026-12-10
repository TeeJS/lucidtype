//go:build darwin

// setup_darwin.go: the setup window's Mac steps (see ui_setup.go for the
// window, setup_windows.go for Windows).
//
//   - Speech: Apple speech on this Mac (macOS 26+) or a speech-to-text server.
//   - Microphone: LucidType asks macOS; the step shows when it's allowed.
//   - Paste method: "Paste for me" (LucidType asks macOS for the keystroke
//     permission) or "Clipboard only" (no permission).
//
// The user never has to hunt through System Settings: every permission is
// requested by a button here, and if macOS doesn't show its own prompt, a
// second button opens the exact page.
package main

import (
	"log"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/TeeJS/lucidtype/internal/mac/audio"
	"github.com/TeeJS/lucidtype/internal/mac/paste"
)

const (
	setupApple  = "Apple speech, on this Mac"
	setupServer = "A speech-to-text server on my network"
)

// setupSpeechStep: Apple speech when this Mac has it, else the server step.
func setupSpeechStep(cfg Config) setupStep {
	server := newServerSetupStep(cfg)
	if !appleSpeechAvailable() {
		return server
	}
	serverBox := container.NewVBox(server.body)
	appleNote := hint("Apple's speech recognition runs on this Mac: nothing to set up. " +
		"(For some languages macOS may use Apple's servers; LucidType tells you if that happens.)")
	choice := widget.NewRadioGroup([]string{setupApple, setupServer}, func(s string) {
		setShown(appleNote, s == setupApple)
		setShown(serverBox, s == setupServer)
	})
	if usesAppleSpeech(cfg) || cfg.WhisperHost == "" {
		choice.SetSelected(setupApple)
	} else {
		choice.SetSelected(setupServer)
	}
	return setupStep{
		title: "Speech to text",
		body: container.NewVBox(
			hint("What should turn your voice into text?"),
			choice, appleNote, serverBox,
		),
		onShow: func() {
			if choice.Selected == setupServer && server.onShow != nil {
				server.onShow()
			}
		},
		onLeave: func(d *Config) error {
			if choice.Selected == setupApple {
				d.SpeechEngine = speechEngineApple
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

// setupMicSteps: none on the Mac. The microphone picker lives inside the
// Microphone permission step below, shown once access is allowed.
func setupMicSteps(cfg Config) []setupStep { return nil }

// setupPermissionSteps: the Mac asks for the microphone (then lets the user
// pick one) and, unless the user picks clipboard-only, for permission to
// send keystrokes.
func setupPermissionSteps(cfg Config) []setupStep {
	return []setupStep{newMacMicSetupStep(cfg), newPasteSetupStep(cfg)}
}

// watchWhileShown polls check every second while its step is on screen and
// the setup window is open, and calls show with the result on Fyne's thread.
// It returns start (for onShow) and stop (for onLeave).
func watchWhileShown(check func() bool, show func(bool)) (start, stop func()) {
	var running atomic.Bool
	stop = func() { running.Store(false) }
	start = func() {
		show(check())
		if !running.CompareAndSwap(false, true) {
			return
		}
		go func() {
			for running.Load() {
				time.Sleep(time.Second)
				ok := check()
				fyne.Do(func() {
					if setupWin == nil { // window closed
						running.Store(false)
						return
					}
					show(ok)
				})
			}
		}()
	}
	return start, stop
}

func newMacMicSetupStep(cfg Config) setupStep {
	status := widget.NewLabel("")
	// The shared picker (ui_setup.go), shown once macOS allows the mic; its
	// level meter only runs while the step is on screen and access is allowed.
	pickerBody, mic := newMicSetupContent(cfg)
	pickerBody.Hide()
	shown := false
	allow := widget.NewButton("Allow microphone", nil)
	open := widget.NewButton("Open Microphone settings", func() { audio.OpenMicrophoneSettings() })
	show := func(bool) {
		st := audio.MicAuthorization()
		switch st {
		case audio.Authorized:
			status.SetText("✓ Allowed")
		case audio.NotDetermined:
			status.SetText("Not asked yet")
		default:
			status.SetText(wrapText("Not allowed: click \"Open Microphone settings\" and switch LucidType on.", hintWidth))
		}
		setShown(allow, st == audio.NotDetermined)
		setShown(open, st == audio.Denied || st == audio.Restricted)
		ok := st == audio.Authorized
		setShown(pickerBody, ok)
		if ok && shown {
			mic.StartMeter() // no-op if already running
		}
	}
	start, stop := watchWhileShown(func() bool { return audio.MicAuthorization() == audio.Authorized }, show)
	allow.OnTapped = func() {
		go func() {
			audio.RequestMicAccess() // macOS's own "allow microphone?" box
			fyne.Do(func() { show(false) })
		}()
	}
	return setupStep{
		title: "Microphone",
		body: container.NewVBox(
			hint("LucidType needs the microphone to hear you. Click the button, then click Allow in the box macOS shows."),
			container.NewHBox(allow, open),
			status,
			pickerBody,
		),
		onShow: func() { shown = true; start() },
		onHide: func() { shown = false; stop(); mic.StopMeter() },
		onLeave: func(d *Config) error {
			if audio.MicAuthorization() == audio.Authorized {
				d.MicDeviceID, d.MicDeviceName = mic.SelectedID(), mic.SelectedName()
			}
			return nil
		},
	}
}

func newPasteSetupStep(cfg Config) setupStep {
	// macOS 27.3+ doesn't let an app ask for this permission or add itself
	// to the list, so the step shows the exact steps and opens the page;
	// older macOS still gets Apple's own box from "Allow pasting".
	status := widget.NewLabel("")
	steps := hint("")
	allow := widget.NewButton("Allow pasting", func() {
		log.Printf("setup: Allow pasting: before %s", paste.PermissionState())
		paste.RequestPostEvents() // Apple's box (before macOS 27.3)
		log.Printf("setup: Allow pasting: after %s", paste.PermissionState())
	})
	open := widget.NewButton("Open System Settings", func() {
		log.Printf("setup: opening the keystroke permission page (%s)", paste.PermissionState())
		paste.OpenAccessibilitySettings()
	})
	if !paste.CanPrompt() {
		allow.Hide()
		open.Importance = widget.HighImportance
	}
	note := hint("")
	permBox := container.NewVBox(steps, container.NewHBox(allow, open), status)

	var choice *widget.RadioGroup
	show := func(bool) {
		perm := paste.KeystrokePermission()
		switch perm {
		case paste.Granted:
			status.SetText("✓ Allowed: LucidType can paste into any app.")
		case paste.ChosenAppsOnly:
			status.SetText(wrapText("✓ Allowed for the apps you chose. "+keystrokeHowTo(perm, true), hintWidth))
		default:
			status.SetText("Not allowed yet.")
		}
		granted := perm != paste.NotGranted
		setShown(steps, !granted)
		// Once allowed for chosen apps, the button becomes the shortcut for
		// adding more (T.J.: users shouldn't have to remember where that is).
		if perm == paste.ChosenAppsOnly {
			open.SetText("Add apps…")
		} else {
			open.SetText("Open System Settings")
		}
		setShown(open, perm != paste.Granted)
		setShown(allow, !granted && paste.CanPrompt())
	}
	steps.SetText(wrapText(keystrokeHowTo(paste.NotGranted, true), hintWidth))
	start, stop := watchWhileShown(paste.CanPostEvents, show)
	ready := false // the initial SetSelected below is not a user choice
	choice = widget.NewRadioGroup([]string{pasteForMe, pasteClipboard}, func(s string) {
		note.SetText(wrapText(pasteMethodNote(s), hintWidth))
		setShown(permBox, s == pasteForMe)
		if ready {
			// Apply the choice the moment it's clicked, not only on Next:
			// T.J. switched to "Paste for me", dictated without pressing
			// Next, and the old "clipboard" setting was still in force.
			savePasteMethodFn(pasteMethodValue(s))
		}
	})
	if cfg.PasteMethod == pasteMethodClipboard {
		choice.SetSelected(pasteClipboard)
	} else {
		choice.SetSelected(pasteForMe)
	}
	ready = true
	return setupStep{
		title: "Pasting",
		body: container.NewVBox(
			hint("How should LucidType hand you the text?"),
			choice, note, permBox,
			hint("(You can change this later in Settings → General.)"),
		),
		onShow: start,
		onHide: stop,
		onLeave: func(d *Config) error {
			d.PasteMethod = pasteMethodValue(choice.Selected)
			return nil
		},
	}
}

// savePasteMethodFn is savePasteMethod; tests swap it out so clicking
// through steps never writes the real config.json.
var savePasteMethodFn = savePasteMethod

// savePasteMethod saves and applies just the paste method, right away.
func savePasteMethod(v string) {
	c := currentConfig()
	if c.PasteMethod == v {
		return
	}
	c.PasteMethod = v
	if err := c.Save(); err != nil {
		log.Printf("setup: couldn't save the paste method: %v", err)
		return
	}
	applyConfigChange(c)
	log.Printf("setup: paste method is now %q", v)
}
