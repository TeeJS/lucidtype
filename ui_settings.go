// ui_settings.go: the Settings window, built with Fyne.
//
// Layout: settings are split across tabs (Dictation / Audio / Cleanup /
// Rewrite / Terms / History / General) so no page is taller than the screen, and the Save /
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

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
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
		return "History"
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
	serverRow := row("Speech server:", serverEdit)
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
	liveHint := narrowHint("(Hold the hotkey and talk. Text is pasted each time you pause.)")
	windowHint := narrowHint("(The hotkey opens a window that listens. You review the text before it's pasted.)")
	pillHint := narrowHint("(Press the hotkey to start and again to stop. Text is pasted once, as you said it.)")
	polishedHint := narrowHint("(Press the hotkey to start and again to stop. Text is polished, then pasted once.)")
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

	pillFinishSelect.SetSelectedIndex(0)
	for i, k := range finishKeys {
		if k == current.PillFinish {
			pillFinishSelect.SetSelectedIndex(i)
		}
	}
	pillStyleHint := container.NewHBox(
		widget.NewLabel("(Style uses the Rewrite tab's AI and prompts.)"),
		widget.NewButton("Open Rewrite", func() { selectSettingsTab("Rewrite") }),
	)

	modeRadio := widget.NewRadioGroup(modeLabels, nil)
	liveRow, dictStartRow, windowRow := rightRow(liveHint), rightRow(dictStartBox), rightRow(windowHint)
	pillRow, polishedRow := rightRow(pillHint), rightRow(polishedHint)
	finishRow, styleRow, styleHintRow := rightRow(pillFinishBox), rightRow(pillStyleBox), rightRow(pillStyleHint)
	// The spacer in a line's label cell stays visible unless the whole line is
	// hidden, so lines are shown and hidden as rows.
	pillFinishSelect.OnChanged = func(string) {
		styleRow.setVisible(modeRadio.Selected == modeLabels[3] && pillFinishSelect.SelectedIndex() == 1)
		relayout()
	}
	showMode := func(i int) {
		liveRow.setVisible(i == 0)
		dictStartRow.setVisible(i == 1)
		windowRow.setVisible(i == 1)
		pillRow.setVisible(i == 2)
		polishedRow.setVisible(i == 3)
		finishRow.setVisible(i == 3)
		styleRow.setVisible(i == 3 && pillFinishSelect.SelectedIndex() == 1)
		styleHintRow.setVisible(i == 3)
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
	wyomingHintRow := rightRow(narrowHint("(Name or IP address of a Wyoming server: Whisper, Parakeet, …)"))

	// The speech-engine choice (Apple speech on a Mac; nothing on Windows,
	// so there this section is exactly the speech-to-text server lines).
	// On a Mac the server lines hide while Apple speech is chosen.
	engine := newSpeechEngineUI(current, []formRow{serverRow, portRow, checkRow, wyomingHintRow}, relayout)

	stopPhraseEdit := newEntry(current.StopPhrase)
	stopPhraseRow := row("Stop phrase:", stopPhraseEdit)
	stopPhraseEdit.SetPlaceHolder("Say it to finish. Blank = off.")
	sendPhraseEdit := newEntry(current.SendPhrase)
	sendPhraseEdit.SetPlaceHolder("Say it to finish and press Enter. Blank = off.")
	sendPhraseRow := row("Send phrase:", sendPhraseEdit)
	rewritePhraseEdit := newEntry(current.RewritePhrase)
	rewritePhraseEdit.SetPlaceHolder("Like: rewrite this. Blank = off.")
	voiceRow := row("Rewrite phrase:", container.NewBorder(nil, nil, nil,
		widget.NewButton("Rewrite AI", func() { selectSettingsTab("Rewrite") }), rewritePhraseEdit))
	stopRows := func() {
		on := modeRadio.Selected == modeLabels[2] || modeRadio.Selected == modeLabels[3]
		stopPhraseRow.setVisible(on)
		voiceRow.setVisible(on)
		sendPhraseRow.setVisible(on && canPressEnter)
	}
	modeChanged := modeRadio.OnChanged
	modeRadio.OnChanged = func(s string) {
		stopRows()
		modeChanged(s)
	}
	stopRows()
	dictationRows := []formRow{
		row("Mode:", modeRadio),
		liveRow, dictStartRow, windowRow, pillRow, polishedRow,
		finishRow, styleRow, styleHintRow,
		row("Hotkey:", dictHK.box),
		stopPhraseRow, sendPhraseRow, voiceRow,
		row("Pause length (ms):", silenceEdit),
		rightRow(narrowHint("(Shorter pastes sooner but is less accurate. 400 works well.)")),
	}
	dictationRows = append(dictationRows, engine.rows()...)
	dictationRows = append(dictationRows,
		serverRow,
		portRow,
		row("Language:", languageEdit),
		checkRow,
		wyomingHintRow,
	)
	// Changes made to the words without AI (tidy.go), in every mode.
	removeFillersCheck := widget.NewCheck("Remove \"um\" and \"uh\"", nil)
	removeFillersCheck.SetChecked(current.RemoveFillers)
	spokenCheck := widget.NewCheck("Type spoken \"comma\" and \"new line\"", nil)
	spokenCheck.SetChecked(current.SpokenFormatting)
	wordRows := []formRow{
		row("Tidy up:", removeFillersCheck),
		rightRow(spokenCheck),
		rightRow(narrowHint("(Also \"new paragraph\" and \"dot\". No AI needed.)")),
	}
	pasteShift := widget.NewCheck("Paste with Ctrl+Shift+V", nil)
	pasteShift.SetChecked(current.PasteWithShift)
	pressEnter := widget.NewCheck("Press Enter after pasting", nil)
	pressEnter.SetChecked(current.PressEnterAfterPaste)
	if canPasteWithShift {
		wordRows = append(wordRows, row("Terminals:", pasteShift),
			rightRow(narrowHint("(For terminal windows. Other apps may paste as plain text.)")))
	}
	if canPressEnter {
		wordRows = append(wordRows, row("Chat:", pressEnter),
			rightRow(narrowHint("(Sends a chat message by itself.)")))
	}
	dictationTab := form(dictationRows...)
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
	manageVolume := widget.NewCheck("Set it on each recording", nil)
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

	keepMicOpen := widget.NewCheck("Keep the microphone open", nil)
	keepMicOpen.SetChecked(!current.CloseMicBetweenRecordings)

	stopMeter, startMeter := mic.StopMeter, mic.StartMeter
	showMeter := widget.NewCheck("Show the live input level", func(on bool) {
		if on {
			startMeter()
		} else {
			stopMeter()
		}
	})
	notifyColor := widget.NewCheck("Change tray-icon color while recording", nil)
	notifyColor.SetChecked(current.NotifyColorChange)
	muteSoundCheck := widget.NewCheck("Mute the PC's sound", nil)
	muteSoundCheck.SetChecked(current.MuteWhileRecording)
	notifyBeep := widget.NewCheck("Beep on record start/stop", nil)
	notifyBeep.SetChecked(current.NotifyBeep)
	audioRows := []formRow{
		row("Microphone:", micCombo),
		rightRow(narrowHint(micDefaultHint)), // per OS: platform_<os>.go
		row("Input level:", manageVolume),
		rightRow(volSlider),
		rightRow(narrowHint(micLevelHint)),
		row("Test:", showMeter),
		rightRow(levelBar),
		rightRow(narrowHint("(Speak and watch the bar.)")),
	}
	if warmMicSupported {
		audioRows = append(audioRows,
			row("First words:", keepMicOpen),
			rightRow(narrowHint("(Catches your first words. Windows shows the mic in use and may not sleep.)")))
	}
	audioRows = append(audioRows, row("While recording:", notifyBeep), rightRow(notifyColor))
	if canMuteSound {
		audioRows = append(audioRows, rightRow(muteSoundCheck))
	}
	audioTab := form(audioRows...)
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
		codexModel: current.CleanerCodexModel, claudeModel: current.ClaudeModel, claudeToken: current.ClaudeToken, win: settingsWinFn,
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
	cleanupRows = append(cleanupRows, row("Prompt:", promptEdit))
	cleanupTab := form(cleanupRows...)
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
		codexModel: current.RewriteCodexModel, claudeModel: current.ClaudeModel, claudeToken: current.ClaudeToken, win: settingsWinFn,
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
	rewriteRows = append(rewriteRows,
		row("Style:", rwStyle),
		row("Custom prompt:", rwCustomEdit),
		rightRow(narrowHint("(Used when Style is Custom.)")),
	)
	rewriteTab := form(rewriteRows...)
	// ---------------- History tab ----------------
	keepHistory := widget.NewCheck("Keep 7 days of what you dictate and clean up", nil)
	keepHistory.SetChecked(!current.HistoryOff)
	pasteHK := newHotkeyField(hotkeyActionPasteLast, current.PasteLastHotkeyModifiers, current.PasteLastHotkeyKey, settingsWinFn)
	pasteHK.onLayout = relayout
	linkHotkeyFields(map[*hotkeyField]string{dictHK: "Dictate", cleanHK: "Cleanup", rwHK: "Rewrite", pasteHK: "Paste last"})
	logDaysEdit := newEntry(strconv.Itoa(current.LogKeepDays))
	historyTab := form(
		row("History:", keepHistory),
		rightRow(narrowHint("(Words only, never audio. Kept on this computer.)")),
		rightRow(container.NewHBox(widget.NewButton("Open history", openHistory))),
		row("Paste last hotkey:", pasteHK.box),
		rightRow(narrowHint("(Pastes the newest entry again.)")),
		row("Keep the log (days):", logDaysEdit),
		rightRow(narrowHint("(The log helps find problems. It includes what you dictate.)")),
	)

	// Names and terms have their own tab (ui_terms.go).
	terms := newTermsEditor(current.Terms, w, relayout)

	// Extra instructions by app (ui_apps.go), where the app can be told.
	apps := newAppsEditor(current.AppRules, w, relayout)

	// ---------------- General tab ----------------
	restoreClipboard := widget.NewCheck("Restore previous clipboard after pasting", nil)
	restoreClipboard.SetChecked(current.RestoreClipboard)
	// Paste method: "paste for me" or "clipboard only" (macOS only; on
	// Windows this adds nothing, see paster_windows.go).
	pasteMethod := newPasteMethodUI(current)
	// Where config.json is kept (Windows portable copies only; nil elsewhere).
	settingsLoc := newSettingsLocationUI()

	pasting := container.NewVBox(append(pasteMethod.objects(),
		restoreClipboard,
		hint("(Leave off: turning it on can paste the wrong text on some PCs.)"),
	)...)
	generalRows := []formRow{row("Pasting:", pasting)}
	if settingsLoc != nil {
		generalRows = append(generalRows, row("Keep settings:", container.NewVBox(settingsLoc.objects()...)))
	}
	generalRows = append(generalRows, wordRows...)
	generalTab := form(generalRows...)
	// Each tab scrolls by itself, so a small window never clips a setting.
	tab := func(title string, content fyne.CanvasObject) *container.TabItem {
		sc := container.NewVScroll(container.NewPadded(content))
		tabScrolls = append(tabScrolls, sc)
		return container.NewTabItem(title, sc)
	}
	tabItems := []*container.TabItem{
		tab("Dictation", dictationTab),
		tab("Audio", audioTab),
		tab("Cleanup", cleanupTab),
		tab("Rewrite", rewriteTab),
		tab("Terms", terms.content()),
		tab("History", historyTab),
		tab("General", generalTab),
	}
	if canReadWindowTitle {
		// After Terms: both are lists of the user's own.
		tabItems = append(tabItems[:5], append([]*container.TabItem{tab("Apps", apps.content())}, tabItems[5:]...)...)
	}
	tabs := container.NewAppTabs(tabItems...)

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
		next.RemoveFillers, next.SpokenFormatting = removeFillersCheck.Checked, spokenCheck.Checked
		next.PasteWithShift, next.PressEnterAfterPaste = pasteShift.Checked, pressEnter.Checked
		next.MuteWhileRecording = muteSoundCheck.Checked
		next.StopPhrase = strings.TrimSpace(stopPhraseEdit.Text)
		next.SendPhrase = strings.TrimSpace(sendPhraseEdit.Text)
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
		next.Terms = terms.terms()
		next.VoiceRewrite, next.RewritePhrase = false, strings.TrimSpace(rewritePhraseEdit.Text)
		next.AppRules = apps.rules()
		days, err := strconv.Atoi(strings.TrimSpace(logDaysEdit.Text))
		if err != nil || days < 1 {
			showError("Invalid number of days", "The log's days to keep must be a number, 1 or more.")
			return
		}
		next.LogKeepDays = days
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
		next.ClaudeToken = strings.TrimSpace(cleanAI.claudeToken.Text) // both tabs show the same
		next.ClaudeModel = cleanAI.selectedClaudeModel()               // the Rewrite tab's dropdown always shows the same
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
		cleanAI.claudeToken, rwAI.claudeToken, logDaysEdit, stopPhraseEdit, sendPhraseEdit, rewritePhraseEdit,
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
