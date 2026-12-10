// ui_settings.go: the Settings window, built with Fyne.
//
// Layout: settings are split across tabs (Dictation / Audio / Cleanup /
// Rewrite / General) so no page is taller than the screen, and the Save /
// Cancel row lives BELOW the tabs — always visible whichever tab is showing.
// Each tab scrolls on its own if the window is made smaller than its content.
//
// The form mirrors Config one-for-one. On Save we validate the new values,
// write them to config.json, and swap the live config (applyConfigChange).
// Hotkey changes need a restart (the chords are registered once at startup);
// the tabs say so.
//
// Threading: every widget lives on Fyne's thread. OpenSettings can be called
// from anywhere; it hands the work to that thread with fyne.Do. Only one
// Settings window exists at a time: asking again brings the open one to the
// front.
package main

import (
	"log"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// settingsWin is the open Settings window, or nil. Only touched on Fyne's
// thread, so it needs no lock.
var settingsWin fyne.Window

// OpenSettings shows the Settings window. Safe to call from any goroutine.
// If Settings is already open, the existing window is brought to the front
// instead of opening a second one.
func OpenSettings() {
	fyne.Do(func() {
		if settingsWin != nil {
			log.Print("settings: already open; bringing it to the front")
			settingsWin.Show()
			settingsWin.RequestFocus()
			raiseWindow(settingsWin)
			return
		}
		settingsWin = buildSettingsWindow()
		settingsWin.Show()
		raiseWindow(settingsWin)
	})
}

// buildSettingsWindow creates the window and all its tabs. Fyne thread only.
func buildSettingsWindow() fyne.Window {
	w := fyneApp.NewWindow("LucidType Settings")

	// Snapshot the current config so the form starts populated correctly.
	current := currentConfig()

	// relayout re-measures every tab's scrolling area after a line is shown
	// or hidden (the start-mode line, the AI picker's lines). Fyne sizes a
	// scroll area's content only when the area itself is resized, so without
	// this a newly shown line would push the bottom of the tab out of reach.
	var tabScrolls []*container.Scroll
	relayout := func() {
		for _, sc := range tabScrolls {
			c := sc.Content
			min := c.MinSize()
			c.Resize(fyne.NewSize(fyne.Max(min.Width, sc.Size().Width), fyne.Max(min.Height, sc.Size().Height)))
			sc.Refresh()
		}
	}

	// ---------------- Dictation tab ----------------
	serverEdit := newEntry(current.WhisperHost)
	portEdit := newEntry(strconv.Itoa(current.WhisperPort))
	languageEdit := newEntry(current.Language)
	serverRow := row("Host (IP or DNS):", serverEdit)
	portRow := row("Port:", portEdit)
	dictMods := newModifierChecks(current.HotkeyModifiers)
	keyCombo := newKeySelect(current.HotkeyKey)
	silenceEdit := newEntry(strconv.Itoa(current.SilenceDurationMs))

	dictStartOptions := []string{"Start with an empty box", "Keep the last dictation and add to it"}
	dictStartCombo := widget.NewSelect(dictStartOptions, nil)
	if current.DictateStartMode == "append" {
		dictStartCombo.SetSelectedIndex(1)
	} else {
		dictStartCombo.SetSelectedIndex(0)
	}
	// The start-mode line only matters when "Dictate in LucidType" is on, so
	// it's shown only then.
	dictStartBox := container.NewBorder(nil, nil, widget.NewLabel("When the window opens:"), nil, dictStartCombo)
	setShown(dictStartBox, current.DictateInWindow)
	dictateInWindow := widget.NewCheck("Dictate in LucidType (capture in a window, then review)", func(on bool) {
		setShown(dictStartBox, on)
		relayout()
	})
	dictateInWindow.SetChecked(current.DictateInWindow)

	// "Connected: …" line: asks the server what it is (Wyoming describe), on
	// open and on "Check". Runs off the UI thread; a dead server only costs
	// a 3 s timeout there, never a frozen window.
	serverStatus := widget.NewLabel("")
	checkServer := func() {
		ep := strings.TrimSpace(serverEdit.Text) + ":" + strings.TrimSpace(portEdit.Text)
		if strings.TrimSpace(serverEdit.Text) == "" {
			serverStatus.SetText("Not set")
			return
		}
		serverStatus.SetText("Checking…")
		go func() {
			label, err := DescribeServer(ep)
			fyne.Do(func() {
				if err != nil {
					serverStatus.SetText("Not connected: " + err.Error())
				} else {
					serverStatus.SetText("Connected: " + label)
				}
			})
		}()
	}
	checkServerBtn := widget.NewButton("Check", checkServer)
	checkServer()
	checkRow := rightRow(container.NewHBox(checkServerBtn, serverStatus))
	wyomingHintRow := rightRow(narrowHint("(Works with any Wyoming speech server: Whisper, Parakeet, …)"))

	// The speech-engine choice (Apple speech on a Mac; nothing on Windows,
	// so there this section is exactly the speech-to-text server lines).
	// On a Mac the server lines hide while Apple speech is chosen.
	engine := newSpeechEngineUI(current, []formRow{serverRow, portRow, checkRow, wyomingHintRow}, relayout)

	dictationTab := container.NewVBox(
		group(engine.title(), form(append(engine.rows(),
			serverRow,
			portRow,
			row("Language:", languageEdit),
			checkRow,
			wyomingHintRow,
		)...)),
		widget.NewSeparator(),
		group("Hotkey",
			widget.NewLabel("Modifiers (at least one required):"),
			dictMods.box(),
			widget.NewLabel("Key:"),
			keyCombo,
			widget.NewLabel("(Restart LucidType to apply hotkey changes.)"),
		),
		widget.NewSeparator(),
		group("Streaming",
			form(row("Silence duration (ms):", silenceEdit)),
			hint("(How long you must pause for a chunk to be sent. Shorter = more responsive, less accurate. ~400ms is a good starting point.)"),
		),
		widget.NewSeparator(),
		group("Output",
			dictateInWindow,
			dictStartBox,
			hint("(When on, the dictation hotkey opens a LucidType window and listens continuously. Click \"Done Dictating\" — or press the hotkey again — to send the text to the review window to clean up, then it's pasted where you started. Applies on your next dictation.)"),
		),
	)

	// ---------------- Audio tab ----------------
	// Enumerate microphones for the device picker. "System Default" (empty ID)
	// is always first; the rest come from the OS. micNames drives the dropdown;
	// micIDs is the parallel list of device IDs we actually save. If listing
	// fails we just offer "System Default" and log it.
	micNames := []string{"System Default"}
	micIDs := []string{""}
	if devs, derr := listCaptureDevices(); derr != nil {
		log.Printf("settings: could not list microphones: %v", derr)
	} else {
		for _, d := range devs {
			label := d.Name
			if label == "" {
				label = d.ID
			}
			micNames = append(micNames, label)
			micIDs = append(micIDs, d.ID)
		}
	}
	micIndex := 0
	for i, id := range micIDs {
		if id == current.MicDeviceID {
			micIndex = i
			break
		}
	}
	micCombo := widget.NewSelect(micNames, nil)
	micCombo.SetSelectedIndex(micIndex)
	selectedMicID := func() string {
		if i := micCombo.SelectedIndex(); i >= 0 && i < len(micIDs) {
			return micIDs[i]
		}
		return ""
	}

	// Microphone input-level slider. When we're managing the level, seed it
	// from config; otherwise show the device's current actual level so that
	// turning "manage" on captures where it already sits rather than jumping.
	volValue := current.MicVolume
	if !current.MicVolumeManage {
		if v, verr := readCaptureVolume(current.MicDeviceID); verr == nil {
			volValue = v
		}
	}
	manageVolume := widget.NewCheck("Set input level on each recording", nil)
	manageVolume.SetChecked(current.MicVolumeManage)
	volSlider := widget.NewSlider(0, 100)
	volSlider.Step = 1
	volSlider.SetValue(float64(volValue))
	// Apply the level live when the user lets go of the slider, so the meter
	// reflects it as you tune and the slider acts as a real mic-level control
	// — not just a value saved on Save. (OnChangeEnded fires only for the
	// user's own drags/taps, never for the SetValue above.)
	volSlider.OnChangeEnded = func(v float64) {
		if verr := applyCaptureVolume(selectedMicID(), int(v)); verr != nil {
			log.Printf("settings: live mic level apply failed: %v", verr)
		}
	}

	// Live "test mic" level meter. Not saved — it's a momentary test mode.
	// While on, a levelMonitor captures from the selected device and a ticker
	// goroutine pushes the peak into the bar (on Fyne's thread via fyne.Do).
	// Torn down when unticked, when the device changes, and when the window
	// closes.
	levelBar := widget.NewProgressBar()
	levelBar.Max = 100
	levelBar.TextFormatter = func() string { return "" } // a meter, not a percentage
	var meter *levelMonitor
	var meterTickStop chan struct{}
	stopMeter := func() {
		if meter == nil {
			return
		}
		close(meterTickStop)
		meter.Stop()
		meter = nil
	}
	startMeter := func() {
		if meter != nil {
			return
		}
		meter = startLevelMonitor(selectedMicID())
		meterTickStop = make(chan struct{})
		go func(stop chan struct{}, mon *levelMonitor) {
			t := time.NewTicker(80 * time.Millisecond)
			defer t.Stop()
			for {
				select {
				case <-stop:
					fyne.Do(func() { levelBar.SetValue(0) }) // final frame: empty bar
					return
				case <-t.C:
					lvl := float64(mon.Level())
					fyne.Do(func() { levelBar.SetValue(lvl) })
				}
			}
		}(meterTickStop, meter)
	}
	showMeter := widget.NewCheck("Test microphone (show live input level)", func(on bool) {
		if on {
			startMeter()
		} else {
			stopMeter()
		}
	})
	// Re-point the live meter at the newly selected device so you can compare
	// mics on the fly. (Hooked after the initial selection so it doesn't fire.)
	micCombo.OnChanged = func(string) {
		if meter != nil {
			stopMeter()
			startMeter()
		}
	}

	audioTab := container.NewVBox(
		group("Microphone",
			widget.NewLabel("Capture device:"),
			micCombo,
			hint(micDefaultHint), // per OS: platform_<os>.go
			manageVolume,
			volSlider,
			hint(micLevelHint),
			showMeter,
			levelBar,
			hint("(Speak and watch the bar. Flat bar = the mic isn't hearing you; raise the level or pick another device.)"),
		),
	)

	// ---------------- Cleanup tab ----------------
	cleanMods := newModifierChecks(current.CleanupHotkeyModifiers)
	cleanupKeyCombo := newKeySelect(current.CleanupHotkeyKey)
	endpointEdit := newEntry(current.CleanerEndpoint)
	modelEdit := newEntry(current.CleanerModel)
	apiKeyEdit := newPasswordEntry(current.APIKey)
	enableReasoning := widget.NewCheck("Let the model \"think\" first (slower; usually unnecessary for grammar)", nil)
	enableReasoning.SetChecked(current.CleanerEnableReasoning)
	cleanAI := newAIPicker(relayout, aiPickerInit{
		backend: current.CleanerBackend,
		owuiURL: current.CleanerOwuiURL, owuiKey: current.CleanerOwuiAPIKey, owuiModel: current.CleanerOwuiModel,
		codexModel: current.CleanerCodexModel,
	}, []formRow{
		row("Endpoint (OpenAI base, incl. /v1):", endpointEdit),
		row("Model:", modelEdit),
		row("API key:", apiKeyEdit),
		rightRow(enableReasoning),
	})
	timeoutEdit := newEntry(strconv.Itoa(current.CleanerTimeoutMs))
	promptEdit := newPromptBox(current.CleanerSystemPrompt)

	cleanupRows := []formRow{
		row("Hotkey modifiers:", cleanMods.box()),
		row("Hotkey key:", cleanupKeyCombo),
	}
	cleanupRows = append(cleanupRows, cleanAI.rows()...)
	cleanupRows = append(cleanupRows, row("Request timeout (ms):", timeoutEdit))
	cleanupTab := container.NewVBox(
		group("Cleanup (fix selected text)",
			form(cleanupRows...),
			widget.NewLabel("System prompt:"),
			promptEdit,
			hint("(Restart LucidType to apply a hotkey change. Everything else applies on Save.)"),
		),
	)

	// ---------------- Rewrite tab ----------------
	rwMods := newModifierChecks(current.RewriteHotkeyModifiers)
	rwKeyCombo := newKeySelect(current.RewriteHotkeyKey)
	rwEndpointEdit := newEntry(current.RewriteEndpoint)
	rwModelEdit := newEntry(current.RewriteModel)
	rwApiKeyEdit := newPasswordEntry(current.RewriteAPIKey)
	rwReasoning := widget.NewCheck("Let the model \"think\" first (slower)", nil)
	rwReasoning.SetChecked(current.RewriteEnableReasoning)
	rwAI := newAIPicker(relayout, aiPickerInit{
		backend: current.RewriteBackend,
		owuiURL: current.RewriteOwuiURL, owuiKey: current.RewriteOwuiAPIKey, owuiModel: current.RewriteOwuiModel,
		codexModel: current.RewriteCodexModel,
	}, []formRow{
		row("Endpoint (OpenAI base, incl. /v1):", rwEndpointEdit),
		row("Model:", rwModelEdit),
		row("API key (blank = use cleanup key):", rwApiKeyEdit),
		rightRow(rwReasoning),
	})
	rwTimeoutEdit := newEntry(strconv.Itoa(current.RewriteTimeoutMs))

	// Style radio: the labels map to the config values below.
	styleLabels := []string{"Professional", "Concise", "Confident", "Custom"}
	styleValues := []string{"professional", "concise", "confident", "custom"}
	rwStyle := widget.NewRadioGroup(styleLabels, nil)
	rwStyle.Horizontal = true
	rwStyle.Required = true // always exactly one style
	rwStyle.SetSelected(styleLabels[0])
	for i, v := range styleValues {
		if v == current.RewriteStyle {
			rwStyle.SetSelected(styleLabels[i])
		}
	}
	rwCustomEdit := newPromptBox(current.RewritePromptCustom)

	rewriteRows := []formRow{
		row("Hotkey modifiers:", rwMods.box()),
		row("Hotkey key:", rwKeyCombo),
	}
	rewriteRows = append(rewriteRows, rwAI.rows()...)
	rewriteRows = append(rewriteRows, row("Request timeout (ms):", rwTimeoutEdit))
	rewriteTab := container.NewVBox(
		group("Rewrite (restyle selected text)",
			form(rewriteRows...),
			widget.NewLabel("Style:"),
			rwStyle,
			widget.NewLabel("Custom prompt (used when Style = Custom):"),
			rwCustomEdit,
			hint("(Restart LucidType to apply a hotkey change. The Professional / Concise / Confident prompts live in config.json; Custom is edited here. Other settings apply on Save.)"),
		),
	)

	// ---------------- General tab ----------------
	claudeTokenEdit := newPasswordEntry(current.ClaudeToken)
	notifyColor := widget.NewCheck("Change tray-icon color while recording", nil)
	notifyColor.SetChecked(current.NotifyColorChange)
	notifyBeep := widget.NewCheck("Beep on record start/stop", nil)
	notifyBeep.SetChecked(current.NotifyBeep)
	restoreClipboard := widget.NewCheck("Restore previous clipboard after pasting", nil)
	restoreClipboard.SetChecked(current.RestoreClipboard)
	// Paste method: "paste for me" or "clipboard only" (macOS only; on
	// Windows this adds nothing, see paster_windows.go).
	pasteMethod := newPasteMethodUI(current)

	generalTab := container.NewVBox(
		group("Claude sign-in (optional)",
			form(row("Claude token:", claudeTokenEdit)),
			hint("(Only used when Cleanup or Rewrite is set to Claude. Leave blank to use Claude Code's own sign-in. To make a token, run \"claude setup-token\" in a terminal and paste what it prints.)"),
		),
		widget.NewSeparator(),
		group("Notifications", notifyColor, notifyBeep),
		widget.NewSeparator(),
		group("Pasting", append(pasteMethod.objects(),
			restoreClipboard,
			hint("(Leave OFF for reliable pasting. When ON, restoring your old clipboard can race the paste on some PCs and cause the wrong text to land.)"),
		)...),
	)

	// Each tab scrolls by itself, so a small window never clips a setting.
	tab := func(title string, content fyne.CanvasObject) *container.TabItem {
		sc := container.NewVScroll(container.NewPadded(content))
		tabScrolls = append(tabScrolls, sc)
		return container.NewTabItem(title, sc)
	}
	tabs := container.NewAppTabs(
		tab("Dictation", dictationTab),
		tab("Audio", audioTab),
		tab("Cleanup", cleanupTab),
		tab("Rewrite", rewriteTab),
		tab("General", generalTab),
	)

	// showError is the old MsgBox(…, IconError): a titled message with an
	// error icon, over the Settings window.
	showError := func(title, msg string) {
		body := container.NewHBox(widget.NewIcon(theme.ErrorIcon()), widget.NewLabel(msg))
		dialog.NewCustom(title, "OK", body, w).Show()
	}

	save := func() {
		// Gather form values into a candidate Config.
		next := current
		next.WhisperHost = serverEdit.Text
		p, err := strconv.Atoi(portEdit.Text)
		if err != nil {
			showError("Invalid port", "Port must be a number.")
			return
		}
		next.WhisperPort = p
		next.Language = languageEdit.Text
		engine.apply(&next)
		// micCombo's index lines up with micIDs ([0] = "" = system default).
		if i := micCombo.SelectedIndex(); i >= 0 && i < len(micIDs) {
			next.MicDeviceID = micIDs[i]
			next.MicDeviceName = ""
			if i > 0 {
				next.MicDeviceName = micNames[i]
			}
		}
		next.MicVolumeManage = manageVolume.Checked
		next.MicVolume = int(volSlider.Value)
		// Apply the level right away so the change is visible in Windows
		// immediately, not only on the next recording.
		if next.MicVolumeManage {
			if verr := applyCaptureVolume(next.MicDeviceID, next.MicVolume); verr != nil {
				log.Printf("settings: could not apply mic level: %v", verr)
			}
		}
		mods := dictMods.selected()
		if len(mods) == 0 {
			showError("No modifier", "Select at least one modifier (Ctrl/Alt/Shift/Win).")
			return
		}
		next.HotkeyModifiers = mods
		if i := keyCombo.SelectedIndex(); i >= 0 {
			next.HotkeyKey = AllowedKeys[i]
		}
		next.NotifyColorChange = notifyColor.Checked
		next.NotifyBeep = notifyBeep.Checked
		next.RestoreClipboard = restoreClipboard.Checked
		pasteMethod.apply(&next)
		sil, err := strconv.Atoi(silenceEdit.Text)
		if err != nil || sil < 50 {
			showError("Invalid silence duration", "Silence duration must be a number ≥ 50 (milliseconds).")
			return
		}
		next.SilenceDurationMs = sil
		next.DictateInWindow = dictateInWindow.Checked
		next.DictateStartMode = "clear"
		if dictStartCombo.SelectedIndex() == 1 {
			next.DictateStartMode = "append"
		}

		// --- Cleanup mode ---
		cmods := cleanMods.selected()
		if len(cmods) == 0 {
			showError("No cleanup modifier", "Select at least one modifier for the cleanup hotkey.")
			return
		}
		next.CleanupHotkeyModifiers = cmods
		if i := cleanupKeyCombo.SelectedIndex(); i >= 0 {
			next.CleanupHotkeyKey = AllowedKeys[i]
		}
		next.CleanerBackend = cleanAI.selected()
		next.CleanerOwuiURL = strings.TrimSpace(cleanAI.owuiURL.Text)
		next.CleanerOwuiAPIKey = strings.TrimSpace(cleanAI.owuiKey.Text)
		next.CleanerOwuiModel = strings.TrimSpace(cleanAI.owuiModel.Text)
		next.CleanerCodexModel = cleanAI.codexModel.Selected
		next.RewriteBackend = rwAI.selected()
		next.RewriteOwuiURL = strings.TrimSpace(rwAI.owuiURL.Text)
		next.RewriteOwuiAPIKey = strings.TrimSpace(rwAI.owuiKey.Text)
		next.RewriteOwuiModel = strings.TrimSpace(rwAI.owuiModel.Text)
		next.RewriteCodexModel = rwAI.codexModel.Selected
		next.ClaudeToken = strings.TrimSpace(claudeTokenEdit.Text)
		next.CleanerEndpoint = endpointEdit.Text
		next.CleanerModel = modelEdit.Text
		next.APIKey = apiKeyEdit.Text
		next.CleanerSystemPrompt = promptEdit.Text
		next.CleanerEnableReasoning = enableReasoning.Checked
		to, err := strconv.Atoi(timeoutEdit.Text)
		if err != nil || to < 1000 {
			showError("Invalid timeout", "Cleanup request timeout must be a number ≥ 1000 (milliseconds).")
			return
		}
		next.CleanerTimeoutMs = to

		// --- Rewrite mode ---
		rwmods := rwMods.selected()
		if len(rwmods) == 0 {
			showError("No rewrite modifier", "Select at least one modifier for the rewrite hotkey.")
			return
		}
		next.RewriteHotkeyModifiers = rwmods
		if i := rwKeyCombo.SelectedIndex(); i >= 0 {
			next.RewriteHotkeyKey = AllowedKeys[i]
		}
		next.RewriteEndpoint = rwEndpointEdit.Text
		next.RewriteModel = rwModelEdit.Text
		next.RewriteAPIKey = rwApiKeyEdit.Text
		next.RewriteEnableReasoning = rwReasoning.Checked
		rwto, err := strconv.Atoi(rwTimeoutEdit.Text)
		if err != nil || rwto < 1000 {
			showError("Invalid timeout", "Rewrite request timeout must be a number ≥ 1000 (milliseconds).")
			return
		}
		next.RewriteTimeoutMs = rwto
		next.RewritePromptCustom = rwCustomEdit.Text
		next.RewriteStyle = "professional"
		for i, l := range styleLabels {
			if l == rwStyle.Selected {
				next.RewriteStyle = styleValues[i]
			}
		}

		// Persist + apply.
		if err := next.Save(); err != nil {
			showError("Save failed", err.Error())
			return
		}
		applyConfigChange(next)
		w.Close()
	}

	saveBtn := widget.NewButton("Save", save)
	saveBtn.Importance = widget.HighImportance
	cancelBtn := widget.NewButton("Cancel", func() { w.Close() })
	buttons := container.NewHBox(layout.NewSpacer(), saveBtn, cancelBtn)

	w.SetContent(container.NewBorder(nil, buttons, nil, nil, tabs))

	// Enter in a one-line field = Save, like the old dialog's default button.
	// (Multi-line prompt boxes keep Enter for new lines.)
	for _, e := range []*widget.Entry{
		serverEdit, portEdit, languageEdit, silenceEdit,
		endpointEdit, modelEdit, apiKeyEdit, timeoutEdit,
		cleanAI.owuiURL, cleanAI.owuiKey, cleanAI.owuiModel,
		rwEndpointEdit, rwModelEdit, rwApiKeyEdit, rwTimeoutEdit,
		rwAI.owuiURL, rwAI.owuiKey, rwAI.owuiModel,
		claudeTokenEdit,
	} {
		e.OnSubmitted = func(string) { save() }
	}

	// Esc = Cancel, like the old dialog. (Fyne delivers this when no text box
	// has the keyboard focus; a focused box keeps Esc for itself.)
	w.Canvas().SetOnTypedKey(func(k *fyne.KeyEvent) {
		if k.Name == fyne.KeyEscape {
			w.Close()
		}
	})

	// Every way the window goes away (Save, Cancel, Esc, the X) ends here:
	// stop the level meter (release the mic) and allow a new window next time.
	w.SetOnClosed(func() {
		stopMeter()
		engine.close()
		settingsWin = nil
	})

	w.Resize(fyne.NewSize(780, 720))
	w.CenterOnScreen()
	log.Printf("settings: opened (%d microphones listed)", len(micIDs)-1)
	return w
}
