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
	"io"
	"log"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// settingsWin is the open Settings window, or nil. Only touched on Fyne's
// thread, so it needs no lock.
var settingsWin fyne.Window

// settingsTabs is the open Settings window's tabs (Fyne thread only), so a
// "Fix the … hotkey" link can open the right one.
var settingsTabs *container.AppTabs

// hotkeySettingsTab is the Settings tab that holds an action's hotkey.
func hotkeySettingsTab(action string) string {
	switch action {
	case hotkeyActionCleanup:
		return "Cleanup"
	case hotkeyActionRewrite:
		return "Rewrite"
	case hotkeyActionPasteLast:
		return "General"
	}
	return "Dictation"
}

// OpenSettingsAtHotkey opens Settings on the tab with that action's hotkey,
// where the line under it says what's wrong. Safe from any goroutine.
func OpenSettingsAtHotkey(action string) {
	OpenSettings()
	fyne.Do(func() { selectSettingsTab(hotkeySettingsTab(action)) })
}

// selectSettingsTab switches the open Settings window to the named tab.
func selectSettingsTab(title string) {
	if settingsTabs == nil {
		return
	}
	for _, it := range settingsTabs.Items {
		if it.Text == title {
			settingsTabs.Select(it)
		}
	}
}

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
	settingsWinFn := func() fyne.Window { return settingsWin }
	dictHK := newHotkeyField(hotkeyActionDictation, current.HotkeyModifiers, current.HotkeyKey, settingsWinFn)
	dictHK.onLayout = relayout
	silenceEdit := newEntry(strconv.Itoa(current.SilenceDurationMs))

	dictStartOptions := []string{"Start with an empty box", "Keep the last dictation and add to it"}
	dictStartCombo := widget.NewSelect(dictStartOptions, nil)
	if current.DictateStartMode == "append" {
		dictStartCombo.SetSelectedIndex(1)
	} else {
		dictStartCombo.SetSelectedIndex(0)
	}
	// The start-mode line only matters in the "LucidType window" mode, so
	// it's shown only then.
	dictStartBox := container.NewBorder(nil, nil, widget.NewLabel("When the window opens:"), nil, dictStartCombo)

	// Dictation mode: four choices, each showing only its own lines.
	// "Live at pauses" is classic push-to-talk; "LucidType window" is the
	// old "Dictate in LucidType" checkbox; the two Hands-free modes are
	// press-to-start, press-to-stop with one paste at the end (pill.go),
	// either raw or polished by the AI first.
	var modeLabels, modeKeys []string
	for _, m := range dictationModes {
		modeLabels = append(modeLabels, m.Label)
		modeKeys = append(modeKeys, m.Key)
	}
	liveHint := hint("(Hold the hotkey and talk. Text is pasted at the cursor each time you pause. Let go to stop.)")
	windowHint := hint("(The hotkey opens a LucidType window and listens until you click \"Done Dictating\" or press the hotkey again. Then the review window lets you clean it up before it's pasted where you started.)")
	pillHint := hint("(Press the hotkey to start: a small recording bar appears (at the bottom of the screen, or where you last dragged it). Press it again to stop, and everything you said is pasted once at the cursor, exactly as you said it. The bar's X cancels and throws it away. The bar's Cleanup and Style buttons polish one recording. Drag the bar by its ⋮ handle to move it; to put it back at the bottom centre, " + trayMenuWhere + " → Reset recording bar position.)")
	polishedHint := hint("(Press the hotkey to start: a small recording bar appears (at the bottom of the screen, or where you last dragged it). Press it again to stop: the text is polished as chosen below, then pasted once at the cursor. The bar's X cancels and throws it away, even while it's working. The bar's Cleanup and Style buttons change the choice for that recording only. Drag the bar by its ⋮ handle to move it; to put it back at the bottom centre, " + trayMenuWhere + " → Reset recording bar position.)")

	finishLabels := []string{"Cleanup: fix grammar and punctuation", "Style: rewrite it in a style"}
	finishKeys := []string{pillFinishCleanup, pillFinishStyle}
	pillStyleLabels := rewriteStyleLabels()
	styleKeys := rewriteStyleKeys()
	pillStyleSelect := widget.NewSelect(pillStyleLabels, nil)
	pillStyleSelect.SetSelectedIndex(0)
	for i, k := range styleKeys {
		if k == current.PillStyle {
			pillStyleSelect.SetSelectedIndex(i)
		}
	}
	pillStyleBox := container.NewBorder(nil, nil, widget.NewLabel("Style:"), nil, pillStyleSelect)
	pillFinishSelect := widget.NewSelect(finishLabels, func(string) {})
	pillFinishBox := container.NewBorder(nil, nil, widget.NewLabel("When you stop:"), nil, pillFinishSelect)
	pillFinishSelect.OnChanged = func(string) {
		setShown(pillStyleBox, pillFinishSelect.SelectedIndex() == 1)
		relayout()
	}
	pillFinishSelect.SetSelectedIndex(0)
	for i, k := range finishKeys {
		if k == current.PillFinish {
			pillFinishSelect.SetSelectedIndex(i)
		}
	}
	setShown(pillStyleBox, pillFinishSelect.SelectedIndex() == 1)
	pillStyleHint := hint("(Style uses the AI and prompts in Settings → Rewrite. Custom needs a custom prompt there.)")

	modeRadio := widget.NewRadioGroup(modeLabels, nil)
	showMode := func(i int) {
		setShown(liveHint, i == 0)
		setShown(dictStartBox, i == 1)
		setShown(windowHint, i == 1)
		setShown(pillHint, i == 2)
		setShown(polishedHint, i == 3)
		setShown(pillFinishBox, i == 3)
		setShown(pillStyleBox, i == 3 && pillFinishSelect.SelectedIndex() == 1)
		setShown(pillStyleHint, i == 3)
	}
	modeTouched := false // set once the user changes the mode here
	modeRadio.OnChanged = func(string) {
		modeTouched = true
		showMode(indexOf(modeLabels, modeRadio.Selected))
		relayout()
	}
	modeRadio.SetSelected(modeLabels[indexOf(modeKeys, current.DictationMode)])
	showMode(indexOf(modeKeys, current.DictationMode))
	modeTouched = false // SetSelected above fired OnChanged; that wasn't the user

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
			dictHK.box,
			widget.NewLabel("(Press Change, then type the keys you want. Applies when you press Save.)"),
		),
		widget.NewSeparator(),
		group("Streaming",
			form(row("Silence duration (ms):", silenceEdit)),
			hint("(How long you must pause for a chunk to be sent. Shorter = more responsive, less accurate. ~400ms is a good starting point.)"),
		),
		widget.NewSeparator(),
		group("Dictation mode",
			modeRadio,
			liveHint,
			dictStartBox,
			windowHint,
			pillHint,
			polishedHint,
			pillFinishBox,
			pillStyleBox,
			pillStyleHint,
		),
	)

	// ---------------- Audio tab ----------------
	// Microphone chooser + live level bar (shared with the setup window).
	mic := newMicPicker(current.MicDeviceID)
	micCombo, levelBar := mic.combo, mic.levelBar
	selectedMicID := mic.SelectedID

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

	keepMicOpen := widget.NewCheck("Keep the microphone open between recordings", nil)
	keepMicOpen.SetChecked(!current.CloseMicBetweenRecordings)

	stopMeter, startMeter := mic.StopMeter, mic.StartMeter
	showMeter := widget.NewCheck("Test microphone (show live input level)", func(on bool) {
		if on {
			startMeter()
		} else {
			stopMeter()
		}
	})
	micGroup := []fyne.CanvasObject{
			widget.NewLabel("Capture device:"),
			micCombo,
			hint(micDefaultHint), // per OS: platform_<os>.go
			manageVolume,
			volSlider,
			hint(micLevelHint),
			showMeter,
			levelBar,
			hint("(Speak and watch the bar. Flat bar = the mic isn't hearing you; raise the level or pick another device.)"),
	}
	if warmMicSupported {
		micGroup = append(micGroup, keepMicOpen,
			hint("(Keeps the half second before you press, so your first words aren't cut off. That audio stays in memory and is thrown away unless you press. Windows shows the mic as in use, and may not sleep on its own. The mic closes while the PC is locked.)"))
	}
	audioTab := container.NewVBox(group("Microphone", micGroup...))

	// ---------------- Cleanup tab ----------------
	cleanHK := newHotkeyField(hotkeyActionCleanup, current.CleanupHotkeyModifiers, current.CleanupHotkeyKey, settingsWinFn)
	cleanHK.onLayout = relayout
	endpointEdit := newEntry(current.CleanerEndpoint)
	modelEdit := newEntry(current.CleanerModel)
	apiKeyEdit := newPasswordEntry(current.APIKey)
	enableReasoning := widget.NewCheck("Let the model \"think\" first (slower; usually unnecessary for grammar)", nil)
	enableReasoning.SetChecked(current.CleanerEnableReasoning)
	cleanAI := newAIPicker(relayout, aiPickerInit{
		backend: current.CleanerBackend,
		owuiURL: current.CleanerOwuiURL, owuiKey: current.CleanerOwuiAPIKey, owuiModel: current.CleanerOwuiModel,
		codexModel: current.CleanerCodexModel, claudeModel: current.ClaudeModel,
	}, []formRow{
		row("Endpoint (OpenAI base, incl. /v1):", endpointEdit),
		row("Model:", modelEdit),
		row("API key:", apiKeyEdit),
		rightRow(enableReasoning),
	})
	timeoutEdit := newEntry(strconv.Itoa(current.CleanerTimeoutMs))
	promptEdit := newPromptBox(current.CleanerSystemPrompt)

	cleanupRows := []formRow{
		row("Hotkey:", cleanHK.box),
	}
	cleanupRows = append(cleanupRows, cleanAI.rows()...)
	cleanupRows = append(cleanupRows, row("Request timeout (ms):", timeoutEdit))
	cleanupTab := container.NewVBox(
		group("Cleanup (fix selected text)",
			form(cleanupRows...),
			widget.NewLabel("System prompt:"),
			promptEdit,
			hint("(Everything here applies when you press Save.)"),
		),
	)

	// ---------------- Rewrite tab ----------------
	rwHK := newHotkeyField(hotkeyActionRewrite, current.RewriteHotkeyModifiers, current.RewriteHotkeyKey, settingsWinFn)
	rwHK.onLayout = relayout
	rwEndpointEdit := newEntry(current.RewriteEndpoint)
	rwModelEdit := newEntry(current.RewriteModel)
	rwApiKeyEdit := newPasswordEntry(current.RewriteAPIKey)
	rwReasoning := widget.NewCheck("Let the model \"think\" first (slower)", nil)
	rwReasoning.SetChecked(current.RewriteEnableReasoning)
	rwAI := newAIPicker(relayout, aiPickerInit{
		backend: current.RewriteBackend,
		owuiURL: current.RewriteOwuiURL, owuiKey: current.RewriteOwuiAPIKey, owuiModel: current.RewriteOwuiModel,
		codexModel: current.RewriteCodexModel, claudeModel: current.ClaudeModel,
	}, []formRow{
		row("Endpoint (OpenAI base, incl. /v1):", rwEndpointEdit),
		row("Model:", rwModelEdit),
		row("API key (blank = use cleanup key):", rwApiKeyEdit),
		rightRow(rwReasoning),
	})
	linkClaudeModelSelects(cleanAI, rwAI)
	rwTimeoutEdit := newEntry(strconv.Itoa(current.RewriteTimeoutMs))

	// Style radio: the labels map to the config values below.
	styleLabels := rewriteStyleLabels()
	styleValues := rewriteStyleKeys()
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
		row("Hotkey:", rwHK.box),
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
			hint("(The Professional / Concise / Confident prompts live in config.json; Custom is edited here. Other settings apply on Save.)"),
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
	// Where config.json is kept (Windows portable copies only; nil elsewhere).
	settingsLoc := newSettingsLocationUI()

	// History and "paste last".
	keepHistory := widget.NewCheck("Keep a 7-day history of what you dictate and clean up", nil)
	keepHistory.SetChecked(!current.HistoryOff)
	pasteHK := newHotkeyField(hotkeyActionPasteLast, current.PasteLastHotkeyModifiers, current.PasteLastHotkeyKey, settingsWinFn)
	pasteHK.onLayout = relayout
	linkHotkeyFields(map[*hotkeyField]string{dictHK: "Dictate", cleanHK: "Cleanup", rwHK: "Rewrite", pasteHK: "Paste last"})

	// Names and terms: imported here, applied on Save.
	terms := current.Terms
	termsLabel := widget.NewLabel("")
	showTerms := func() {
		if len(terms) == 1 {
			termsLabel.SetText("1 term")
		} else {
			termsLabel.SetText(strconv.Itoa(len(terms)) + " terms")
		}
	}
	showTerms()
	importTerms := widget.NewButton("Import CSV…", func() {
		d := dialog.NewFileOpen(func(f fyne.URIReadCloser, err error) {
			if err == nil && f == nil {
				return // cancelled
			}
			var list []Term
			if err == nil {
				defer f.Close()
				var data []byte
				if data, err = io.ReadAll(io.LimitReader(f, 1<<20)); err == nil {
					list, err = parseTermsCSV(data)
				}
			}
			if err != nil {
				dialog.ShowError(err, w)
				return
			}
			terms = list
			showTerms()
			termsLabel.SetText(termsLabel.Text + " (press Save to keep them)")
		}, w)
		d.SetFilter(storage.NewExtensionFileFilter([]string{".csv"}))
		d.Show()
	})
	clearTerms := widget.NewButton("Remove all", func() {
		terms = nil
		showTerms()
	})

	generalTab := container.NewVBox(
		group("History and paste last",
			keepHistory,
			container.NewHBox(widget.NewButton("Open history", openHistory)),
			form(row("Paste last hotkey:", pasteHK.box)),
			hint("(Keeps the words only, never the audio, on this PC. This includes text you select for Cleanup or Rewrite, as it was and as it came out. The hotkey pastes the newest entry again. Everything applies when you press Save.)"),
		),
		widget.NewSeparator(),
		group("Names and terms",
			container.NewHBox(importTerms, clearTerms, termsLabel),
			hint("(A CSV file: the term in the first column, then, if you like, how it often comes out wrong in the next columns. Those are replaced in every mode, and Cleanup and Rewrite are told the spellings. Importing replaces the list.)"),
		),
		widget.NewSeparator(),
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
	if settingsLoc != nil {
		generalTab.Add(widget.NewSeparator())
		generalTab.Add(group("Keep settings", settingsLoc.objects()...))
	}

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

	var saveBtn *widget.Button
	// saveNote reports a hotkey check that is still running after Save, or
	// its late result (startSavedHotkeyCheck).
	saveNote := widget.NewLabel("")
	saveNote.Hide()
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
		next.MicDeviceID, next.MicDeviceName = mic.SelectedID(), mic.SelectedName()
		next.MicVolumeManage = manageVolume.Checked
		next.CloseMicBetweenRecordings = !keepMicOpen.Checked
		next.MicVolume = int(volSlider.Value)
		// Apply the level right away so the change is visible in Windows
		// immediately, not only on the next recording.
		if next.MicVolumeManage {
			if verr := applyCaptureVolume(next.MicDeviceID, next.MicVolume); verr != nil {
				log.Printf("settings: could not apply mic level: %v", verr)
			}
		}
		next.HotkeyModifiers, next.HotkeyKey = dictHK.Modifiers(), dictHK.Key()
		next.HistoryOff = !keepHistory.Checked
		next.PasteLastHotkeyModifiers, next.PasteLastHotkeyKey = pasteHK.Modifiers(), pasteHK.Key()
		next.Terms = terms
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
		// The mode and the recording bar's spot can change while this
		// window is open (tray menu, a drag). They're taken from the live
		// config at the moment of saving (below, under configWriteMu),
		// unless the mode was changed HERE, so Save never quietly puts an
		// old value back.
		if modeTouched {
			next.DictationMode = modeKeys[indexOf(modeLabels, modeRadio.Selected)]
		}
		if i := pillFinishSelect.SelectedIndex(); i >= 0 {
			next.PillFinish = finishKeys[i]
		}
		if i := pillStyleSelect.SelectedIndex(); i >= 0 {
			next.PillStyle = styleKeys[i]
		}
		next.DictateStartMode = "clear"
		if dictStartCombo.SelectedIndex() == 1 {
			next.DictateStartMode = "append"
		}

		// --- Cleanup mode ---
		next.CleanupHotkeyModifiers, next.CleanupHotkeyKey = cleanHK.Modifiers(), cleanHK.Key()
		next.CleanerBackend = cleanAI.selected()
		next.CleanerOwuiURL = strings.TrimSpace(cleanAI.owuiURL.Text)
		next.CleanerOwuiAPIKey = strings.TrimSpace(cleanAI.owuiKey.Text)
		next.CleanerOwuiModel = strings.TrimSpace(cleanAI.owuiModel.Text)
		next.CleanerCodexModel = cleanAI.codexModelValue()
		next.RewriteBackend = rwAI.selected()
		next.RewriteOwuiURL = strings.TrimSpace(rwAI.owuiURL.Text)
		next.RewriteOwuiAPIKey = strings.TrimSpace(rwAI.owuiKey.Text)
		next.RewriteOwuiModel = strings.TrimSpace(rwAI.owuiModel.Text)
		next.RewriteCodexModel = rwAI.codexModelValue()
		next.ClaudeToken = strings.TrimSpace(claudeTokenEdit.Text)
		next.ClaudeModel = cleanAI.selectedClaudeModel() // the Rewrite tab's dropdown always shows the same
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
		next.RewriteHotkeyModifiers, next.RewriteHotkeyKey = rwHK.Modifiers(), rwHK.Key()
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

		// Persist + apply, holding configWriteMu so a tray click, drag or
		// bar click can't save in between and be overwritten.
		configWriteMu.Lock()
		live := currentConfig()
		if !modeTouched {
			next.DictationMode = live.DictationMode
		}
		next.DictateInWindow = next.DictationMode == dictationModeWindow
		next.PillPos = live.PillPos // dragged/reset live, never from this window
		if next.DictationMode == dictationModePillPolished && next.PillFinish == pillFinishStyle && next.PillStyle == "custom" && strings.TrimSpace(next.RewritePromptCustom) == "" {
			configWriteMu.Unlock()
			showError("Custom needs a prompt", "Hands-free – polished is set to the Custom style, but no custom prompt is set. Type one in the Rewrite tab's Custom prompt box, or pick another style under Dictation → When you stop.")
			return
		}
		changedHotkeys := changedHotkeyActions(live, next)
		// A changed "Keep settings" choice is recorded directly before the
		// save, so the save writes to the newly chosen place; if either
		// fails, the earlier place is put back.
		undoLoc, locErr := settingsLoc.apply()
		if locErr != nil {
			configWriteMu.Unlock()
			showError("Can't keep settings there", locErr.Error())
			return
		}
		err = next.Save()
		if err == nil {
			applyConfigChange(next)
		} else {
			undoLoc()
		}
		configWriteMu.Unlock()
		if err != nil {
			showError("Save failed", err.Error())
			return
		}
		if len(changedHotkeys) == 0 {
			w.Close()
			return
		}
		// A changed hotkey is re-registered now. Wait for the real result
		// before closing: if the OS refused it, stay open on its tab so the
		// problem is seen, rather than closing on a hotkey that does nothing.
		// A result that is slow to come is not a success: the window stays
		// open and says so, and reacts to the result when it arrives.
		saveBtn.Disable()
		saveBtn.SetText("Checking the hotkeys…")
		saveNote.Hide()
		// The check outlives this window: if it is closed before the
		// answer, a refusal is still reported and Settings reopened on it.
		slowShown := false
		startSavedHotkeyCheck(changedHotkeys, next, w, savedCheckUI{
			onSlow: func(pending []string) {
				slowShown = true
				saveBtn.SetText("Save")
				saveBtn.Enable()
				selectSettingsTab(hotkeySettingsTab(pending[0]))
				saveNote.SetText(wrapText(hotkeySlowNote(pending), 60))
				saveNote.Show()
			},
			onSettled: func(failed []string) {
				saveBtn.SetText("Save")
				saveBtn.Enable()
				if len(failed) == 0 {
						if !slowShown {
							w.Close() // the usual case: everything works
							return
						}
						// The user may be editing again after the "still
						// checking" note; confirm instead of closing.
					saveNote.SetText(wrapText("Saved. "+hotkeyWorksNote(changedHotkeys), 60))
					saveNote.Show()
					return
				}
				saveNote.Hide()
				var problems, details []string
				for _, a := range failed {
					st := getHotkeyStatus(a)
					problems = append(problems, hotkeyActionLabel(a)+": "+st.problem())
					if d := st.detail(); d != "" {
						details = append(details, "Details ("+hotkeyActionLabel(a)+"): "+d)
					}
				}
				selectSettingsTab(hotkeySettingsTab(failed[0]))
				msg := "Your settings were saved. " + strings.Join(problems, " ") +
					" Change the affected hotkeys, then Save again."
				if len(details) > 0 {
					msg += "\n\n" + strings.Join(details, "\n")
				}
				showError("Saved, but a hotkey isn't working", wrapText(msg, 60))
			},
		})
	}

	saveBtn = widget.NewButton("Save", save)
	saveBtn.Importance = widget.HighImportance
	cancelBtn := widget.NewButton("Cancel", func() { w.Close() })
	// The note can run to three lines; the buttons keep their own height
	// beside it (an HBox would stretch them to the note's height).
	buttons := container.NewBorder(nil, nil, nil,
		container.NewCenter(container.NewHBox(saveBtn, cancelBtn)), saveNote)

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
		for _, f := range []*hotkeyField{dictHK, cleanHK, rwHK, pasteHK} {
			f.detach()
		}
		settingsTabs = nil
		stopMeter()
		engine.close()
		settingsWin = nil
	})

	settingsTabs = tabs
	w.Resize(fyne.NewSize(780, 720))
	w.CenterOnScreen()
	log.Printf("settings: opened (%d microphones listed)", len(mic.ids)-1)
	return w
}
