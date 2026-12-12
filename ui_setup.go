// ui_setup.go: the first-run setup window (T.J., 2026-12-09: "a 1st run
// setup that walks the user through this", on both platforms).
//
// One step per screen, with Back / Next and "Skip setup":
//  1. Welcome     — what LucidType does and its three hotkeys
//  2. Speech      — setupSpeechStep() (seam: server on Windows; the Mac adds
//     Apple speech)
//  3. Permissions — setupPermissionSteps() (seam: none on Windows; the Mac
//     adds microphone and paste permission)
//  4. AI          — which AI does cleanup and rewrite
//  5. Try it      — dictate into a box in this window to see it all work
//
// The steps edit one draft Config. It is saved and applied when the user
// leaves the AI step (so "Try it" uses the new settings) and again on Finish.
// Skip saves what has been entered so far and opens Settings instead.
//
// It opens on first run (Config.SetupPending) and from the tray menu's
// "Run setup again…".
package main

import (
	"fmt"
	"log"
	"net/url"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

// setupStep is one screen of the setup window. Platform files build their
// own steps with the same type (see setup_windows.go).
type setupStep struct {
	title string
	body  fyne.CanvasObject
	// onShow runs each time the step appears (optional), e.g. to focus a box.
	onShow func()
	// onHide runs when the step is left by Back or Next, or the window
	// closes (optional), e.g. to release the microphone.
	onHide func()
	// onLeave copies the step's fields into the draft config when the user
	// presses Next (optional). A non-nil error keeps the user on the step
	// and is shown under the step's content.
	onLeave func(draft *Config) error
}

// setupWin is the open setup window, or nil. Fyne thread only.
var setupWin fyne.Window

// OpenSetup shows the setup window. Safe from any goroutine.
// setupShowStep jumps the open setup window to a step (nil when closed).
// Fyne thread.
var setupShowStep func(int)

// setupHotkeyFields are the Welcome step's hotkey fields, detached when the
// setup window closes.
var setupHotkeyFields []*hotkeyField

// setupRelayout re-measures the open setup step's scroll area after a line
// in it is shown or hidden (nil when setup is closed). Fyne thread only.
var setupRelayout func()

func OpenSetup() { fyne.Do(openSetupNow) }

// OpenSetupAtHotkeys opens setup on its hotkey step, also when it is already
// open on a later step (startup recovery for a hotkey that doesn't work).
func OpenSetupAtHotkeys() {
	fyne.Do(func() {
		openSetupNow()
		if setupShowStep != nil {
			setupShowStep(0) // the Welcome step, where the hotkeys are chosen
		}
	})
}

func openSetupNow() {
	if setupWin != nil {
		setupWin.Show()
		setupWin.RequestFocus()
		raiseWindow(setupWin)
		return
	}
	setupWin = buildSetupWindow()
	setupWin.Show()
	raiseWindow(setupWin)
}

// saveSetupDraft writes the draft to config.json and makes it live.
func saveSetupDraft(draft Config) error {
	if err := draft.Save(); err != nil {
		return err
	}
	applyConfigChange(draft)
	return nil
}

func buildSetupWindow() fyne.Window {
	w := fyneApp.NewWindow("LucidType Setup")
	draft := currentConfig()

	steps := []setupStep{newWelcomeSetupStep(draft), setupSpeechStep(draft)}
	steps = append(steps, setupMicSteps(draft)...)
	steps = append(steps, setupPermissionSteps(draft)...)
	steps = append(steps, newAISetupStep(draft), newTrySetupStep(draft))

	title := widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	counter := widget.NewLabel("")
	errLabel := widget.NewLabel("")
	errLabel.Importance = widget.DangerImportance
	errLabel.Hide()
	body := container.NewStack()

	backBtn := widget.NewButton("Back", nil)
	nextBtn := widget.NewButton("Next", nil)
	nextBtn.Importance = widget.HighImportance
	skipBtn := widget.NewButton("Skip setup", nil)

	cur := 0
	var show func(int)
	setupShowStep = func(i int) { show(i) }
	hideCurrent := func() {
		if h := steps[cur].onHide; h != nil {
			h()
		}
	}
	show = func(i int) {
		hideCurrent()
		cur = i
		s := steps[i]
		title.SetText(s.title)
		counter.SetText(fmt.Sprintf("Step %d of %d", i+1, len(steps)))
		errLabel.Hide()
		sc := container.NewVScroll(container.NewPadded(s.body))
		body.Objects = []fyne.CanvasObject{sc}
		body.Refresh()
		setupRelayout = func() {
			c := sc.Content
			min := c.MinSize()
			c.Resize(fyne.NewSize(fyne.Max(min.Width, sc.Size().Width), fyne.Max(min.Height, sc.Size().Height)))
			sc.Refresh()
		}
		setShown(backBtn, i > 0)
		if i == len(steps)-1 {
			nextBtn.SetText("Finish")
			setShown(skipBtn, false)
		} else {
			nextBtn.SetText("Next")
			setShown(skipBtn, true)
		}
		if s.onShow != nil {
			s.onShow()
		}
	}

	finished := false
	finish := func(openSettings bool) {
		draft.SetupPending = false
		if err := saveSetupDraft(draft); err != nil {
			errLabel.SetText("Couldn't save the settings: " + err.Error())
			errLabel.Show()
			return
		}
		log.Printf("setup: done (skipped=%v)", openSettings)
		finished = true
		w.Close()
		if openSettings {
			OpenSettings()
		}
	}

	nextBtn.OnTapped = func() {
		if leave := steps[cur].onLeave; leave != nil {
			if err := leave(&draft); err != nil {
				errLabel.SetText(err.Error())
				errLabel.Show()
				return
			}
		}
		if cur == len(steps)-1 {
			finish(false)
			return
		}
		// Save before "Try it", so the hotkeys use the settings just entered.
		if cur == len(steps)-2 {
			if err := saveSetupDraft(draft); err != nil {
				errLabel.SetText("Couldn't save the settings: " + err.Error())
				errLabel.Show()
				return
			}
		}
		show(cur + 1)
	}
	backBtn.OnTapped = func() { show(cur - 1) }
	skipBtn.OnTapped = func() { finish(true) }

	w.SetOnClosed(func() {
		hideCurrent()
		for _, f := range setupHotkeyFields {
			f.detach()
		}
		setupHotkeyFields = nil
		setupShowStep = nil
		setupRelayout = nil
		setupWin = nil
		if !finished {
			// Closed with the X: keep setup pending, so it opens again next
			// time, but keep anything already saved.
			log.Print("setup: closed before finishing; it will open again next start")
		}
	})

	header := container.NewBorder(nil, nil, nil, counter, title)
	buttons := container.NewHBox(skipBtn, layout.NewSpacer(), backBtn, nextBtn)
	w.SetContent(container.NewBorder(header, container.NewVBox(errLabel, buttons), nil, nil, body))
	w.Resize(fyne.NewSize(680, 520))
	show(0)
	return w
}

// ---- Step: Hotkeys (T.J., 2026-12-09: choose the hotkeys during setup) ----

func newWelcomeSetupStep(cfg Config) setupStep {
	win := func() fyne.Window { return setupWin }
	dict := newHotkeyField(hotkeyActionDictation, cfg.HotkeyModifiers, cfg.HotkeyKey, win)
	clean := newHotkeyField(hotkeyActionCleanup, cfg.CleanupHotkeyModifiers, cfg.CleanupHotkeyKey, win)
	rw := newHotkeyField(hotkeyActionRewrite, cfg.RewriteHotkeyModifiers, cfg.RewriteHotkeyKey, win)
	linkHotkeyFields(map[*hotkeyField]string{dict: "Dictate", clean: "Clean up", rw: "Rewrite"})
	setupHotkeyFields = []*hotkeyField{dict, clean, rw}
	for _, f := range setupHotkeyFields {
		f.onLayout = func() {
			if setupRelayout != nil {
				setupRelayout()
			}
		}
	}
	body := container.NewVBox(
		hint("LucidType types what you say into any app, and fixes or restyles text you've selected. "+
			"Each starts from a hotkey. Keep these, or press Change and type the keys you want:"),
		form(
			row("Dictate:", dict.box),
			row("Clean up:", clean.box),
			row("Rewrite:", rw.box),
		),
		hint("Dictate: hold it, speak, let go. Clean up and Rewrite: select text first, then press it."),
		hint("This setup takes about two minutes. You can change everything later in Settings "+
			"("+trayMenuWhere+"), or run this setup again from the same menu."),
	)
	// Windows portable copies only: where to keep the settings.
	settingsLoc := newSettingsLocationUI()
	if settingsLoc != nil {
		body.Add(widget.NewSeparator())
		body.Add(group("Keep LucidType's settings", settingsLoc.objects()...))
	}
	return setupStep{
		title: "Welcome to LucidType: your hotkeys",
		body:  body,
		onLeave: func(d *Config) error {
			// Record the choice and move the settings saved so far, so
			// every later save in this setup lands in the chosen place.
			if settingsLoc != nil && (settingsLoc.selected() != settingsLocation() || settingsLocationPending()) {
				if err := chooseSettingsLocation(settingsLoc.selected()); err != nil {
					return err
				}
			}
			d.HotkeyModifiers, d.HotkeyKey = dict.Modifiers(), dict.Key()
			d.CleanupHotkeyModifiers, d.CleanupHotkeyKey = clean.Modifiers(), clean.Key()
			d.RewriteHotkeyModifiers, d.RewriteHotkeyKey = rw.Modifiers(), rw.Key()
			return nil
		},
	}
}

// ---- Step: speech-to-text server (Windows' speech step; the Mac offers it
// as one of two choices) ----

// newServerSetupStep asks for the Wyoming speech server and checks it.
func newServerSetupStep(cfg Config) setupStep {
	host := newEntry(cfg.WhisperHost)
	host.SetPlaceHolder("e.g. 192.168.1.50")
	port := newEntry(strconv.Itoa(cfg.WhisperPort))
	status := widget.NewLabel("")
	check := widget.NewButton("Check", func() {
		h := strings.TrimSpace(host.Text)
		if h == "" {
			status.SetText("Enter the server's address first.")
			return
		}
		status.SetText("Checking…")
		ep := h + ":" + strings.TrimSpace(port.Text)
		go func() {
			label, err := DescribeServer(ep)
			fyne.Do(func() {
				if err != nil {
					status.SetText("Not connected: " + err.Error())
				} else {
					status.SetText("Connected: " + label)
				}
			})
		}()
	})
	return setupStep{
		title: "Speech-to-text server",
		body: container.NewVBox(
			hint("LucidType sends your voice to a speech-to-text server on your network and types back what it hears. "+
				"Any Wyoming speech server works (Whisper, Parakeet, …)."),
			form(
				row("Host (IP or DNS):", host),
				row("Port:", port),
				rightRow(container.NewHBox(check, status)),
			),
			hint("(The server's address and port come from whoever set it up; Wyoming speech servers usually use port 10300.)"),
			ttsSttLink(),
		),
		onShow: func() {
			if setupWin != nil {
				setupWin.Canvas().Focus(host)
			}
		},
		onLeave: func(d *Config) error {
			h := strings.TrimSpace(host.Text)
			if h == "" {
				return fmt.Errorf("Enter the server's address, or press Skip setup to do it later in Settings.")
			}
			p, err := strconv.Atoi(strings.TrimSpace(port.Text))
			if err != nil || p < 1 || p > 65535 {
				return fmt.Errorf("The port must be a number from 1 to 65535.")
			}
			d.WhisperHost, d.WhisperPort = h, p
			return nil
		},
	}
}

// ---- Step: AI for cleanup and rewrite ----

func newAISetupStep(cfg Config) setupStep {
	endpoint := newEntry(cfg.CleanerEndpoint)
	model := newEntry(cfg.CleanerModel)
	key := newPasswordEntry(cfg.APIKey)
	var picker *aiPicker
	picker = newAIPicker(func() {}, aiPickerInit{
		backend: cfg.CleanerBackend,
		owuiURL: cfg.CleanerOwuiURL, owuiKey: cfg.CleanerOwuiAPIKey, owuiModel: cfg.CleanerOwuiModel,
		codexModel: cfg.CleanerCodexModel,
	}, []formRow{
		row("Endpoint (OpenAI base, incl. /v1):", endpoint),
		row("Model:", model),
		row("API key:", key),
	})
	return setupStep{
		title: "AI for cleanup and rewrite",
		body: container.NewVBox(
			hint("Cleanup fixes grammar and filler words in text you've selected; Rewrite restyles it. "+
				"Both use the AI you pick here. You can give Rewrite a different AI later in Settings → Rewrite."),
			form(picker.rows()...),
			hint("(Dictation doesn't need an AI. If you don't have one yet, leave this as it is and press Next.)"),
		),
		onLeave: func(d *Config) error {
			b := picker.selected()
			d.CleanerBackend, d.RewriteBackend = b, b
			d.CleanerEndpoint, d.RewriteEndpoint = strings.TrimSpace(endpoint.Text), strings.TrimSpace(endpoint.Text)
			d.CleanerModel, d.RewriteModel = strings.TrimSpace(model.Text), strings.TrimSpace(model.Text)
			d.APIKey = strings.TrimSpace(key.Text)
			d.RewriteAPIKey = "" // blank = use the cleanup key
			d.CleanerOwuiURL, d.RewriteOwuiURL = strings.TrimSpace(picker.owuiURL.Text), strings.TrimSpace(picker.owuiURL.Text)
			d.CleanerOwuiAPIKey, d.RewriteOwuiAPIKey = strings.TrimSpace(picker.owuiKey.Text), strings.TrimSpace(picker.owuiKey.Text)
			d.CleanerOwuiModel, d.RewriteOwuiModel = strings.TrimSpace(picker.owuiModel.Text), strings.TrimSpace(picker.owuiModel.Text)
			d.CleanerCodexModel, d.RewriteCodexModel = picker.codexModel.Selected, picker.codexModel.Selected
			return nil
		},
	}
}

// ---- Step: Try it ----

func newTrySetupStep(cfg Config) setupStep {
	box := widget.NewMultiLineEntry()
	box.Wrapping = fyne.TextWrapWord
	box.SetPlaceHolder("Your words appear here.")
	box.SetMinRowsVisible(6)
	steps := widget.NewLabel("")
	// A hotkey that doesn't work is said plainly, with a way straight back
	// to the step where it's chosen, instead of telling the user to press it.
	problem := widget.NewLabel("")
	problem.Importance = widget.DangerImportance
	changeBtn := widget.NewButton("Change the hotkeys", func() {
		if setupShowStep != nil {
			setupShowStep(0) // the Welcome step, where the hotkeys are chosen
		}
	})
	problemBox := container.NewVBox(problem, container.NewHBox(changeBtn))
	problemBox.Hide()
	// Platform note (macOS clipboard-only mode: "press ⌘V"); empty and
	// hidden on Windows. Set on show, since the paste step may change it.
	pasteNote := hint("")
	pasteNote.Hide()
	render := func() {
		// Read the hotkeys now: the user may have just changed them.
		t := tryItText(currentConfig(), getHotkeyStatus(hotkeyActionDictation), getHotkeyStatus(hotkeyActionCleanup))
		steps.SetText(wrapText(t.steps, hintWidth))
		problem.SetText(wrapText(t.problem, hintWidth))
		setShown(problemBox, t.problem != "")
		setShown(box, t.canDictate)
	}
	var removeListener func()
	return setupStep{
		title: "Try it",
		body: container.NewVBox(
			problemBox,
			steps,
			box,
			pasteNote,
			hint("Nothing appears? Press Back to the speech step and press Check to test the connection."),
			widget.NewSeparator(),
			hint("More options are in Settings: rewrite styles, prompts, the microphone level, sounds and more."),
			// A button, not directions: nobody should have to go looking for it.
			container.NewHBox(widget.NewButton("Open Settings", OpenSettings),
				hint("(Later: "+trayMenuWhere+" and choose Settings…)")),
		),
		onShow: func() {
			setShown(pasteNote, tryItPasteNote() != "")
			pasteNote.SetText(wrapText(tryItPasteNote(), hintWidth))
			render()
			// The hotkeys were just saved and are being registered: follow
			// the result as it arrives.
			removeListener = onHotkeyStatus(func() { fyne.Do(render) })
			if setupWin != nil {
				setupWin.Canvas().Focus(box)
			}
		},
		onHide: func() {
			if removeListener != nil {
				removeListener()
				removeListener = nil
			}
		},
	}
}

// tryItContent is what the Try it step says.
type tryItContent struct {
	steps      string // the numbered instructions
	problem    string // hotkeys that don't work, or ""
	canDictate bool   // the dictation hotkey works, so the box is useful
}

// tryItText builds the Try it step from the hotkeys' real registration
// results: it only tells the user to press a hotkey that works.
func tryItText(c Config, dict, clean hotkeyStatus) tryItContent {
	if dict.State == hotkeyPending || clean.State == hotkeyPending {
		return tryItContent{steps: "Checking that the hotkeys work…"}
	}
	var problems []string
	dictOK := !dict.failed()
	cleanOK := !clean.failed()
	if !dictOK {
		problems = append(problems, "The Dictate hotkey isn't working: "+dict.problem())
	}
	if !cleanOK {
		problems = append(problems, "The Cleanup hotkey isn't working: "+clean.problem())
	}
	out := tryItContent{canDictate: dictOK}
	if len(problems) > 0 {
		out.problem = strings.Join(problems, "\n") + "\nPress Change the hotkeys to pick different ones."
	}
	dictKeys := hotkeyLabel(c.HotkeyModifiers, c.HotkeyKey)
	cleanKeys := hotkeyLabel(c.CleanupHotkeyModifiers, c.CleanupHotkeyKey)
	switch {
	case dictOK && cleanOK:
		out.steps = "1. Click in the box below.\n" +
			"2. Hold " + dictKeys + ", say a sentence, then let go. Your words should appear in the box.\n" +
			"3. Optional: select the text and press " + cleanKeys + " to try cleanup. Apply puts the result back."
	case dictOK:
		out.steps = "1. Click in the box below.\n" +
			"2. Hold " + dictKeys + ", say a sentence, then let go. Your words should appear in the box."
	default:
		out.steps = "Dictation can't be tried until its hotkey works."
	}
	return out
}

// ---- Step: Microphone (T.J., 2026-12-09: pick the app's mic during setup,
// on both platforms). Windows shows it as its own step; the Mac embeds
// newMicSetupContent in its Microphone step once access is allowed. ----

// newMicSetupContent is the picker + level bar + hint, and the picker itself
// (so a step can start/stop its meter and read the choice).
func newMicSetupContent(cfg Config) (fyne.CanvasObject, *micPicker) {
	mic := newMicPicker(cfg.MicDeviceID)
	body := container.NewVBox(
		hint("Pick the microphone LucidType should listen to. \"System Default\" follows the default microphone in your system's sound settings."),
		mic.combo,
		hint("Speak now: the bar should move. If it stays flat, pick another microphone."),
		mic.levelBar,
	)
	return body, mic
}

// newMicSetupStep is the stand-alone Microphone step.
func newMicSetupStep(cfg Config) setupStep {
	body, mic := newMicSetupContent(cfg)
	return setupStep{
		title:  "Microphone",
		body:   body,
		onShow: mic.StartMeter,
		onHide: mic.StopMeter,
		onLeave: func(d *Config) error {
			d.MicDeviceID, d.MicDeviceName = mic.SelectedID(), mic.SelectedName()
			return nil
		},
	}
}

// ttsSttDownloadURL is T.J.'s free Windows speech server (Wyoming STT + TTS).
const ttsSttDownloadURL = "https://github.com/TeeJS/tts-stt-windows/releases"

// ttsSttLink is "No server yet? Download TTS-STT for Windows", opened through
// openURL (platform seam) rather than Fyne's default, see platform_windows.go.
func ttsSttLink() fyne.CanvasObject {
	u, _ := url.Parse(ttsSttDownloadURL)
	link := widget.NewHyperlink("Download TTS-STT for Windows", u)
	link.OnTapped = func() { openURL(ttsSttDownloadURL) }
	return container.NewHBox(widget.NewLabel("No server yet?"), link,
		widget.NewLabel("(runs on a Windows PC)"))
}
