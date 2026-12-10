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
	status := widget.NewLabel("")
	allow := widget.NewButton("Allow pasting", nil)
	open := widget.NewButton("Open the settings page", func() { paste.OpenAccessibilitySettings() })
	fallback := hint("Didn't see a box from macOS? Click \"Open the settings page\" and switch LucidType on " +
		"(the list is called Accessibility, or \"System & App Protection Override\" on newer macOS).")
	note := hint("")
	permBox := container.NewVBox(container.NewHBox(allow, open), status, fallback)

	var choice *widget.RadioGroup
	// fallbackText, once the 2 s fallback has fired, replaces "Not allowed
	// yet" so the once-a-second check doesn't wipe the instructions.
	fallbackText := ""
	show := func(granted bool) {
		switch {
		case granted:
			status.SetText("✓ Allowed")
		case fallbackText != "":
			status.SetText(fallbackText)
		default:
			status.SetText("Not allowed yet")
		}
		setShown(allow, !granted)
		setShown(open, !granted)
		setShown(fallback, !granted)
	}
	start, stop := watchWhileShown(paste.CanPostEvents, show)
	allow.OnTapped = func() {
		// On Fyne's (main) thread: macOS's own box, which also lists LucidType.
		log.Printf("setup: Allow pasting: before %s", paste.PermissionState())
		paste.RequestPostEvents()
		log.Printf("setup: Allow pasting: after %s", paste.PermissionState())
		// Fallback: if nothing is granted 2 s later (no box, or the user
		// hasn't flipped the switch yet), open the page AND show LucidType
		// in Finder, so it can be dragged into the list. Never leave the
		// button doing nothing visible.
		go func() {
			time.Sleep(2 * time.Second)
			if paste.CanPostEvents() {
				return
			}
			log.Printf("setup: still not granted (%s); opening the settings page and revealing the app", paste.PermissionState())
			paste.OpenAccessibilitySettings()
			time.Sleep(700 * time.Millisecond)
			paste.RevealApp()
			fyne.Do(func() {
				// Pre-broken like every hint: an unbroken long label widens
				// the window and pushes its buttons off screen.
				fallbackText = wrapText("In System Settings, switch LucidType ON. Not in the list? Drag LucidType "+
					"from the Finder window into the list, then switch it on.", hintWidth)
				show(paste.CanPostEvents())
			})
		}()
	}
	choice = widget.NewRadioGroup([]string{pasteForMe, pasteClipboard}, func(s string) {
		note.SetText(wrapText(pasteMethodNote(s), hintWidth))
		setShown(permBox, s == pasteForMe)
	})
	if cfg.PasteMethod == pasteMethodClipboard {
		choice.SetSelected(pasteClipboard)
	} else {
		choice.SetSelected(pasteForMe)
	}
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
