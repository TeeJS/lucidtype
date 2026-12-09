// settings.go: a modal settings dialog built with github.com/lxn/walk.
//
// Why walk: it's the most pragmatic Go GUI option for a Windows-only tool.
// Native Win32 widgets via syscall under the hood, no CGO, no embedded
// browser, and adds only ~2MB to the binary. The declarative subpackage
// lets us describe the layout as nested structs rather than imperative
// CreateWindowEx + dialog procedure boilerplate.
//
// Layout: settings are split across a TabWidget (Dictation / Audio / Cleanup /
// General) so no single page is taller than the screen, and the Save/Cancel
// row lives BELOW the tabs — always visible regardless of which tab (or how
// tall a tab's content) is showing.
//
// Threading: walk's message loop and systray's message loop don't play
// nicely on the same OS thread. We solve it by spawning each settings
// dialog on its own goroutine with runtime.LockOSThread — walk's
// Dialog.Run() then pumps messages on that thread for the dialog's
// lifetime and returns when the user clicks OK/Cancel. systray continues
// undisturbed on the main goroutine.
//
// We guard against opening multiple settings windows at once with an
// atomic flag — second clicks of "Settings" while a dialog is open are
// no-ops.

package main

import (
	"log"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

// settingsOpen tracks whether a settings dialog is currently displayed.
// We use atomic ops instead of a mutex because we only need a simple
// "is open / set open / set closed" check, not synchronized critical
// sections.
var settingsOpen atomic.Bool

// OpenSettings shows the settings dialog. Safe to call from any goroutine.
// The call returns immediately; the dialog itself runs on a dedicated
// goroutine. If a settings dialog is already open, this call is a no-op
// (the existing window stays focused).
func OpenSettings() {
	if !settingsOpen.CompareAndSwap(false, true) {
		log.Print("settings: dialog already open; ignoring duplicate request")
		return
	}
	go func() {
		defer settingsOpen.Store(false)
		// LockOSThread because walk's message loop talks to user32 directly
		// and Win32 windows are owned by the thread that created them.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		if err := runSettingsDialog(); err != nil {
			log.Printf("settings: dialog error: %v", err)
		}
	}()
}

// runSettingsDialog builds and runs the modal settings window. Returns
// nil on Cancel/OK normally; non-nil on Win32 errors creating the window.
//
// The form mirrors Config one-for-one. On OK we validate the new values,
// write them to disk, swap appConfig over, and re-register the hotkey
// (since modifiers/key may have changed).
func runSettingsDialog() error {
	var dlg *walk.Dialog
	var serverEdit, portEdit, languageEdit, silenceEdit, hotkeyKeyCombo *walk.LineEdit
	var keyCombo, micCombo *walk.ComboBox
	var modCtrl, modAlt, modShift, modWin *walk.CheckBox
	var notifyColor, notifyBeep, restoreClipboard, manageVolume, showMeter *walk.CheckBox
	var dictateInWindow *walk.CheckBox
	var volSlider *walk.Slider
	var levelBar *walk.ProgressBar
	var okBtn, cancelBtn *walk.PushButton
	// Cleanup-mode widgets.
	var endpointEdit, modelEdit, apiKeyEdit, timeoutEdit *walk.LineEdit
	var cleanAI, rwAI aiPicker
	var dictStartBox *walk.Composite
	var dictStartCombo *walk.ComboBox
	var claudeTokenEdit *walk.LineEdit
	var cleanupKeyCombo *walk.ComboBox
	var cleanupModCtrl, cleanupModAlt, cleanupModShift, cleanupModWin, enableReasoning *walk.CheckBox
	var promptEdit *walk.TextEdit
	// Rewrite-mode widgets.
	var rwEndpointEdit, rwModelEdit, rwApiKeyEdit, rwTimeoutEdit *walk.LineEdit
	var rwKeyCombo *walk.ComboBox
	var rwModCtrl, rwModAlt, rwModShift, rwModWin, rwReasoning *walk.CheckBox
	var rwStyleProf, rwStyleConc, rwStyleConf, rwStyleCustom *walk.RadioButton
	var rwCustomEdit *walk.TextEdit
	_ = hotkeyKeyCombo // silence linter — placeholder if we ever swap LineEdit for ComboBox

	// Snapshot the current config so the form starts populated correctly.
	current := currentConfig()
	hasMod := map[string]bool{}
	for _, m := range current.HotkeyModifiers {
		hasMod[m] = true
	}
	cleanupHasMod := map[string]bool{}
	for _, m := range current.CleanupHotkeyModifiers {
		cleanupHasMod[m] = true
	}
	rwHasMod := map[string]bool{}
	for _, m := range current.RewriteHotkeyModifiers {
		rwHasMod[m] = true
	}

	// Enumerate microphones for the device picker. "System Default" (empty ID)
	// is always first; the rest come from WASAPI. micNames drives the dropdown;
	// micIDs is the parallel list of endpoint IDs we actually persist. If
	// enumeration fails we just offer "System Default" and log it.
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

	// Microphone input-level slider. When we're managing the level, seed it
	// from config; otherwise show the device's current actual level so that
	// turning "manage" on captures where it already sits rather than jumping.
	volValue := current.MicVolume
	if !current.MicVolumeManage {
		if v, verr := readCaptureVolume(current.MicDeviceID); verr == nil {
			volValue = v
		}
	}

	// Live "test mic" level meter. Not persisted — it's a momentary test mode.
	// While on, a levelMonitor captures from the selected device and a ticker
	// goroutine pushes the peak into the progress bar (on the GUI thread via
	// dlg.Synchronize). Torn down when unchecked, when the device changes, and
	// when the dialog closes (the post-Run stopMeter() below).
	var meter *levelMonitor
	var meterTickStop chan struct{}
	meterRunning := false

	// dialogReady gates handlers that would otherwise fire while the dialog is
	// still being constructed (e.g. the volume slider's initial Value set must
	// NOT push a level change to the system mic). Flipped true after Create().
	dialogReady := false

	stopMeter := func() {
		if !meterRunning {
			return
		}
		meterRunning = false
		close(meterTickStop)
		if meter != nil {
			meter.Stop()
			meter = nil
		}
	}
	startMeter := func() {
		if meterRunning {
			return
		}
		id := ""
		if i := micCombo.CurrentIndex(); i >= 0 && i < len(micIDs) {
			id = micIDs[i]
		}
		meter = startLevelMonitor(id)
		meterTickStop = make(chan struct{})
		meterRunning = true
		go func(stop chan struct{}, mon *levelMonitor) {
			t := time.NewTicker(80 * time.Millisecond)
			defer t.Stop()
			for {
				select {
				case <-stop:
					// Final frame: zero the bar (runs only if the dialog is
					// still alive; a no-op once it's closed).
					dlg.Synchronize(func() {
						if levelBar != nil {
							levelBar.SetValue(0)
						}
					})
					return
				case <-t.C:
					lvl := mon.Level()
					dlg.Synchronize(func() {
						if levelBar != nil {
							levelBar.SetValue(lvl)
						}
					})
				}
			}
		}(meterTickStop, meter)
	}

	err := (Dialog{
		AssignTo:      &dlg,
		Title:         "LucidType Settings",
		MinSize:       Size{Width: 460, Height: 560},
		Layout:        VBox{},
		DefaultButton: &okBtn,
		CancelButton:  &cancelBtn,
		Children: []Widget{
			TabWidget{
				Pages: []TabPage{
					TabPage{
						Title:  "Dictation",
						Layout: VBox{},
						Children: []Widget{
							GroupBox{
								Title:  "Whisper Server",
								Layout: Grid{Columns: 2},
								Children: []Widget{
									Label{Text: "Host (IP or DNS):"},
									LineEdit{AssignTo: &serverEdit, Text: current.WhisperHost},
									Label{Text: "Port:"},
									LineEdit{AssignTo: &portEdit, Text: strconv.Itoa(current.WhisperPort)},
									Label{Text: "Language:"},
									LineEdit{AssignTo: &languageEdit, Text: current.Language},
								},
							},
							GroupBox{
								Title:  "Hotkey",
								Layout: VBox{},
								Children: []Widget{
									Label{Text: "Modifiers (at least one required):"},
									Composite{
										Layout: HBox{},
										Children: []Widget{
											CheckBox{AssignTo: &modCtrl, Text: "Ctrl", Checked: hasMod["Ctrl"]},
											CheckBox{AssignTo: &modAlt, Text: "Alt", Checked: hasMod["Alt"]},
											CheckBox{AssignTo: &modShift, Text: "Shift", Checked: hasMod["Shift"]},
											CheckBox{AssignTo: &modWin, Text: "Win", Checked: hasMod["Win"]},
										},
									},
									Label{Text: "Key:"},
									ComboBox{
										AssignTo:     &keyCombo,
										Model:        AllowedKeys,
										CurrentIndex: indexOf(AllowedKeys, current.HotkeyKey),
									},
									Label{Text: "(Restart LucidType to apply hotkey changes.)"},
								},
							},
							GroupBox{
								Title:  "Streaming",
								Layout: Grid{Columns: 2},
								Children: []Widget{
									Label{Text: "Silence duration (ms):"},
									LineEdit{AssignTo: &silenceEdit, Text: strconv.Itoa(current.SilenceDurationMs)},
									Label{Text: "(How long you must pause for a chunk to be sent. Shorter = more responsive, less accurate. ~400ms is a good starting point.)", ColumnSpan: 2},
								},
							},
							GroupBox{
								Title:  "Output",
								Layout: VBox{},
								Children: []Widget{
									CheckBox{AssignTo: &dictateInWindow, Text: "Dictate in LucidType (capture in a window, then review)", Checked: current.DictateInWindow,
										OnCheckedChanged: func() { dictStartBox.SetVisible(dictateInWindow.Checked()) }},
									Composite{
										AssignTo: &dictStartBox,
										Visible:  current.DictateInWindow,
										Layout:   HBox{MarginsZero: true},
										Children: []Widget{
											Label{Text: "When the window opens:"},
											ComboBox{
												AssignTo:     &dictStartCombo,
												Model:        []string{"Start with an empty box", "Keep the last dictation and add to it"},
												CurrentIndex: map[bool]int{false: 0, true: 1}[current.DictateStartMode == "append"],
											},
											HSpacer{},
										},
									},
									Label{Text: "(When on, the dictation hotkey opens a LucidType window and listens continuously. Click \"Done Dictating\" — or press the hotkey again — to send the text to the review window to clean up, then it's pasted where you started. Applies on your next dictation.)"},
								},
							},
							VSpacer{},
						},
					},
					TabPage{
						Title:  "Audio",
						Layout: VBox{},
						Children: []Widget{
							GroupBox{
								Title:  "Microphone",
								Layout: VBox{},
								Children: []Widget{
									Label{Text: "Capture device:"},
									ComboBox{
										AssignTo:     &micCombo,
										Model:        micNames,
										CurrentIndex: micIndex,
										OnCurrentIndexChanged: func() {
											// Re-point the live meter at the newly selected
											// device so you can compare mics on the fly.
											if meterRunning {
												stopMeter()
												startMeter()
											}
										},
									},
									Label{Text: "(\"System Default\" follows your Windows default mic. Applies on your next dictation.)"},
									CheckBox{AssignTo: &manageVolume, Text: "Set input level on each recording", Checked: current.MicVolumeManage},
									Slider{
										AssignTo: &volSlider,
										MinValue: 0,
										MaxValue: 100,
										Value:    volValue,
										OnValueChanged: func() {
											// Apply the level live (Tracking is off, so this
											// fires on thumb release) so the meter reflects it as
											// you tune, and the slider acts as a real mic-level
											// control — not just a value saved on OK. Guarded so
											// the initial Value set during construction is inert.
											if !dialogReady {
												return
											}
											id := ""
											if i := micCombo.CurrentIndex(); i >= 0 && i < len(micIDs) {
												id = micIDs[i]
											}
											if verr := applyCaptureVolume(id, volSlider.Value()); verr != nil {
												log.Printf("settings: live mic level apply failed: %v", verr)
											}
										},
									},
									Label{Text: "(System-wide: changes the Windows mic level for every app, not just LucidType.)"},
									CheckBox{
										AssignTo: &showMeter,
										Text:     "Test microphone (show live input level)",
										OnClicked: func() {
											if showMeter.Checked() {
												startMeter()
											} else {
												stopMeter()
											}
										},
									},
									ProgressBar{AssignTo: &levelBar, MinValue: 0, MaxValue: 100, Value: 0},
									Label{Text: "(Speak and watch the bar. Flat bar = the mic isn't hearing you; raise the level or pick another device.)"},
								},
							},
							VSpacer{},
						},
					},
					TabPage{
						Title:  "Cleanup",
						Layout: VBox{},
						Children: []Widget{
							GroupBox{
								Title:  "Cleanup (fix selected text)",
								Layout: Grid{Columns: 2},
								Children: []Widget{
									Label{Text: "Hotkey modifiers:"},
									Composite{
										Layout: HBox{MarginsZero: true},
										Children: []Widget{
											CheckBox{AssignTo: &cleanupModCtrl, Text: "Ctrl", Checked: cleanupHasMod["Ctrl"]},
											CheckBox{AssignTo: &cleanupModAlt, Text: "Alt", Checked: cleanupHasMod["Alt"]},
											CheckBox{AssignTo: &cleanupModShift, Text: "Shift", Checked: cleanupHasMod["Shift"]},
											CheckBox{AssignTo: &cleanupModWin, Text: "Win", Checked: cleanupHasMod["Win"]},
										},
									},
									Label{Text: "Hotkey key:"},
									ComboBox{
										AssignTo:     &cleanupKeyCombo,
										Model:        AllowedKeys,
										CurrentIndex: indexOf(AllowedKeys, current.CleanupHotkeyKey),
									},
									Composite{
										ColumnSpan: 2,
										Layout:     Grid{Columns: 2, MarginsZero: true},
										Children: cleanAI.widgets(aiPickerInit{
											backend: current.CleanerBackend,
											owuiURL: current.CleanerOwuiURL, owuiKey: current.CleanerOwuiAPIKey, owuiModel: current.CleanerOwuiModel,
										}, []Widget{
											Label{Text: "Endpoint (OpenAI base, incl. /v1):"},
											LineEdit{AssignTo: &endpointEdit, Text: current.CleanerEndpoint},
											Label{Text: "Model:"},
											LineEdit{AssignTo: &modelEdit, Text: current.CleanerModel},
											Label{Text: "API key:"},
											LineEdit{AssignTo: &apiKeyEdit, Text: current.APIKey, PasswordMode: true},
											CheckBox{AssignTo: &enableReasoning, Text: "Let the model \"think\" first (slower; usually unnecessary for grammar)", Checked: current.CleanerEnableReasoning, ColumnSpan: 2},
										}),
									},
									Label{Text: "Request timeout (ms):"},
									LineEdit{AssignTo: &timeoutEdit, Text: strconv.Itoa(current.CleanerTimeoutMs)},
									Label{Text: "System prompt:", ColumnSpan: 2},
									TextEdit{AssignTo: &promptEdit, Text: current.CleanerSystemPrompt, ColumnSpan: 2, MinSize: Size{Height: 90}},
									Label{Text: "(Restart LucidType to apply a hotkey change. Everything else applies on Save.)", ColumnSpan: 2},
								},
							},
							VSpacer{},
						},
					},
					TabPage{
						Title:  "Rewrite",
						Layout: VBox{},
						Children: []Widget{
							GroupBox{
								Title:  "Rewrite (restyle selected text)",
								Layout: Grid{Columns: 2},
								Children: []Widget{
									Label{Text: "Hotkey modifiers:"},
									Composite{
										Layout: HBox{MarginsZero: true},
										Children: []Widget{
											CheckBox{AssignTo: &rwModCtrl, Text: "Ctrl", Checked: rwHasMod["Ctrl"]},
											CheckBox{AssignTo: &rwModAlt, Text: "Alt", Checked: rwHasMod["Alt"]},
											CheckBox{AssignTo: &rwModShift, Text: "Shift", Checked: rwHasMod["Shift"]},
											CheckBox{AssignTo: &rwModWin, Text: "Win", Checked: rwHasMod["Win"]},
										},
									},
									Label{Text: "Hotkey key:"},
									ComboBox{
										AssignTo:     &rwKeyCombo,
										Model:        AllowedKeys,
										CurrentIndex: indexOf(AllowedKeys, current.RewriteHotkeyKey),
									},
									Composite{
										ColumnSpan: 2,
										Layout:     Grid{Columns: 2, MarginsZero: true},
										Children: rwAI.widgets(aiPickerInit{
											backend: current.RewriteBackend,
											owuiURL: current.RewriteOwuiURL, owuiKey: current.RewriteOwuiAPIKey, owuiModel: current.RewriteOwuiModel,
										}, []Widget{
											Label{Text: "Endpoint (OpenAI base, incl. /v1):"},
											LineEdit{AssignTo: &rwEndpointEdit, Text: current.RewriteEndpoint},
											Label{Text: "Model:"},
											LineEdit{AssignTo: &rwModelEdit, Text: current.RewriteModel},
											Label{Text: "API key (blank = use cleanup key):"},
											LineEdit{AssignTo: &rwApiKeyEdit, Text: current.RewriteAPIKey, PasswordMode: true},
											CheckBox{AssignTo: &rwReasoning, Text: "Let the model \"think\" first (slower)", Checked: current.RewriteEnableReasoning, ColumnSpan: 2},
										}),
									},
									Label{Text: "Request timeout (ms):"},
									LineEdit{AssignTo: &rwTimeoutEdit, Text: strconv.Itoa(current.RewriteTimeoutMs)},
									Label{Text: "Style:", ColumnSpan: 2},
									Composite{
										Layout:     HBox{MarginsZero: true},
										ColumnSpan: 2,
										Children: []Widget{
											RadioButton{AssignTo: &rwStyleProf, Text: "Professional"},
											RadioButton{AssignTo: &rwStyleConc, Text: "Concise"},
											RadioButton{AssignTo: &rwStyleConf, Text: "Confident"},
											RadioButton{AssignTo: &rwStyleCustom, Text: "Custom"},
										},
									},
									Label{Text: "Custom prompt (used when Style = Custom):", ColumnSpan: 2},
									TextEdit{AssignTo: &rwCustomEdit, Text: current.RewritePromptCustom, ColumnSpan: 2, MinSize: Size{Height: 90}},
									Label{Text: "(Restart LucidType to apply a hotkey change. The Professional / Concise / Confident prompts live in config.json; Custom is edited here. Other settings apply on Save.)", ColumnSpan: 2},
								},
							},
							VSpacer{},
						},
					},
					TabPage{
						Title:  "General",
						Layout: VBox{},
						Children: []Widget{
							GroupBox{
								Title:  "Claude sign-in (optional)",
								Layout: Grid{Columns: 2},
								Children: []Widget{
									Label{Text: "Claude token:"},
									LineEdit{AssignTo: &claudeTokenEdit, Text: current.ClaudeToken, PasswordMode: true},
									Label{Text: "(Only used when Cleanup or Rewrite is set to Claude. Leave blank to use Claude Code's own sign-in. To make a token, run \"claude setup-token\" in a terminal and paste what it prints.)", ColumnSpan: 2},
								},
							},
							GroupBox{
								Title:  "Notifications",
								Layout: VBox{},
								Children: []Widget{
									CheckBox{AssignTo: &notifyColor, Text: "Change tray-icon color while recording", Checked: current.NotifyColorChange},
									CheckBox{AssignTo: &notifyBeep, Text: "Beep on record start/stop", Checked: current.NotifyBeep},
								},
							},
							GroupBox{
								Title:  "Pasting",
								Layout: VBox{},
								Children: []Widget{
									CheckBox{AssignTo: &restoreClipboard, Text: "Restore previous clipboard after pasting", Checked: current.RestoreClipboard},
									Label{Text: "(Leave OFF for reliable pasting. When ON, restoring your old clipboard can race the paste on some PCs and cause the wrong text to land.)"},
								},
							},
							VSpacer{},
						},
					},
				},
			},
			Composite{
				Layout: HBox{},
				Children: []Widget{
					HSpacer{},
					PushButton{
						AssignTo: &okBtn,
						Text:     "Save",
						OnClicked: func() {
							// Gather form values into a candidate Config.
							next := current
							next.WhisperHost = serverEdit.Text()
							p, err := strconv.Atoi(portEdit.Text())
							if err != nil {
								walk.MsgBox(dlg, "Invalid port", "Port must be a number.", walk.MsgBoxIconError)
								return
							}
							next.WhisperPort = p
							next.Language = languageEdit.Text()
							// micCombo's index lines up with micIDs ([0] = "" = system default).
							if i := micCombo.CurrentIndex(); i >= 0 && i < len(micIDs) {
								next.MicDeviceID = micIDs[i]
								next.MicDeviceName = ""
								if i > 0 {
									next.MicDeviceName = micNames[i]
								}
							}
							next.MicVolumeManage = manageVolume.Checked()
							next.MicVolume = volSlider.Value()
							// Apply the level right away so the change is visible
							// in Windows immediately, not only on the next record.
							if next.MicVolumeManage {
								if verr := applyCaptureVolume(next.MicDeviceID, next.MicVolume); verr != nil {
									log.Printf("settings: could not apply mic level: %v", verr)
								}
							}
							var mods []string
							if modCtrl.Checked() {
								mods = append(mods, "Ctrl")
							}
							if modAlt.Checked() {
								mods = append(mods, "Alt")
							}
							if modShift.Checked() {
								mods = append(mods, "Shift")
							}
							if modWin.Checked() {
								mods = append(mods, "Win")
							}
							if len(mods) == 0 {
								walk.MsgBox(dlg, "No modifier", "Select at least one modifier (Ctrl/Alt/Shift/Win).", walk.MsgBoxIconError)
								return
							}
							next.HotkeyModifiers = mods
							if keyCombo.CurrentIndex() >= 0 {
								next.HotkeyKey = AllowedKeys[keyCombo.CurrentIndex()]
							}
							next.NotifyColorChange = notifyColor.Checked()
							next.NotifyBeep = notifyBeep.Checked()
							next.RestoreClipboard = restoreClipboard.Checked()
							sil, err := strconv.Atoi(silenceEdit.Text())
							if err != nil || sil < 50 {
								walk.MsgBox(dlg, "Invalid silence duration",
									"Silence duration must be a number ≥ 50 (milliseconds).",
									walk.MsgBoxIconError)
								return
							}
							next.SilenceDurationMs = sil
							next.DictateInWindow = dictateInWindow.Checked()
							next.DictateStartMode = "clear"
							if dictStartCombo.CurrentIndex() == 1 {
								next.DictateStartMode = "append"
							}

							// --- Cleanup mode ---
							var cmods []string
							if cleanupModCtrl.Checked() {
								cmods = append(cmods, "Ctrl")
							}
							if cleanupModAlt.Checked() {
								cmods = append(cmods, "Alt")
							}
							if cleanupModShift.Checked() {
								cmods = append(cmods, "Shift")
							}
							if cleanupModWin.Checked() {
								cmods = append(cmods, "Win")
							}
							if len(cmods) == 0 {
								walk.MsgBox(dlg, "No cleanup modifier", "Select at least one modifier for the cleanup hotkey.", walk.MsgBoxIconError)
								return
							}
							next.CleanupHotkeyModifiers = cmods
							if cleanupKeyCombo.CurrentIndex() >= 0 {
								next.CleanupHotkeyKey = AllowedKeys[cleanupKeyCombo.CurrentIndex()]
							}
							next.CleanerBackend = cleanAI.selected()
							next.CleanerOwuiURL = strings.TrimSpace(cleanAI.owuiURL.Text())
							next.CleanerOwuiAPIKey = strings.TrimSpace(cleanAI.owuiKey.Text())
							next.CleanerOwuiModel = strings.TrimSpace(cleanAI.owuiModel.Text())
							next.RewriteBackend = rwAI.selected()
							next.RewriteOwuiURL = strings.TrimSpace(rwAI.owuiURL.Text())
							next.RewriteOwuiAPIKey = strings.TrimSpace(rwAI.owuiKey.Text())
							next.RewriteOwuiModel = strings.TrimSpace(rwAI.owuiModel.Text())
							next.ClaudeToken = strings.TrimSpace(claudeTokenEdit.Text())
							next.CleanerEndpoint = endpointEdit.Text()
							next.CleanerModel = modelEdit.Text()
							next.APIKey = apiKeyEdit.Text()
							next.CleanerSystemPrompt = promptEdit.Text()
							next.CleanerEnableReasoning = enableReasoning.Checked()
							to, err := strconv.Atoi(timeoutEdit.Text())
							if err != nil || to < 1000 {
								walk.MsgBox(dlg, "Invalid timeout", "Cleanup request timeout must be a number ≥ 1000 (milliseconds).", walk.MsgBoxIconError)
								return
							}
							next.CleanerTimeoutMs = to

							// --- Rewrite mode ---
							var rwmods []string
							if rwModCtrl.Checked() {
								rwmods = append(rwmods, "Ctrl")
							}
							if rwModAlt.Checked() {
								rwmods = append(rwmods, "Alt")
							}
							if rwModShift.Checked() {
								rwmods = append(rwmods, "Shift")
							}
							if rwModWin.Checked() {
								rwmods = append(rwmods, "Win")
							}
							if len(rwmods) == 0 {
								walk.MsgBox(dlg, "No rewrite modifier", "Select at least one modifier for the rewrite hotkey.", walk.MsgBoxIconError)
								return
							}
							next.RewriteHotkeyModifiers = rwmods
							if rwKeyCombo.CurrentIndex() >= 0 {
								next.RewriteHotkeyKey = AllowedKeys[rwKeyCombo.CurrentIndex()]
							}
							next.RewriteEndpoint = rwEndpointEdit.Text()
							next.RewriteModel = rwModelEdit.Text()
							next.RewriteAPIKey = rwApiKeyEdit.Text()
							next.RewriteEnableReasoning = rwReasoning.Checked()
							rwto, err := strconv.Atoi(rwTimeoutEdit.Text())
							if err != nil || rwto < 1000 {
								walk.MsgBox(dlg, "Invalid timeout", "Rewrite request timeout must be a number ≥ 1000 (milliseconds).", walk.MsgBoxIconError)
								return
							}
							next.RewriteTimeoutMs = rwto
							next.RewritePromptCustom = rwCustomEdit.Text()
							switch {
							case rwStyleConc.Checked():
								next.RewriteStyle = "concise"
							case rwStyleConf.Checked():
								next.RewriteStyle = "confident"
							case rwStyleCustom.Checked():
								next.RewriteStyle = "custom"
							default:
								next.RewriteStyle = "professional"
							}

							// Persist + apply.
							if err := next.Save(); err != nil {
								walk.MsgBox(dlg, "Save failed", err.Error(), walk.MsgBoxIconError)
								return
							}
							applyConfigChange(next)
							dlg.Accept()
						},
					},
					PushButton{
						AssignTo:  &cancelBtn,
						Text:      "Cancel",
						OnClicked: func() { dlg.Cancel() },
					},
				},
			},
		},
	}).Create(nil)
	if err != nil {
		return err
	}
	// The dialog is fully built; interactive handlers (live volume apply) may
	// now act.
	dialogReady = true

	// Seed the rewrite-style radio from config (RadioButton has no declarative
	// Checked field, so we set it after the widgets exist).
	switch current.RewriteStyle {
	case "concise":
		rwStyleConc.SetChecked(true)
	case "confident":
		rwStyleConf.SetChecked(true)
	case "custom":
		rwStyleCustom.SetChecked(true)
	default:
		rwStyleProf.SetChecked(true)
	}

	// Center on screen and run the modal loop. Run() returns once the dialog
	// is dismissed (OK/Cancel/Esc/X), so this covers every close path.
	dlg.Run()

	// Tear down the level meter if it was running — stop the capture thread and
	// release the device. Safe to call when it's already stopped.
	stopMeter()
	return nil
}

// indexOf returns the position of needle in haystack, or 0 if not found.
// Used to seed ComboBox CurrentIndex from the current config string.
func indexOf(haystack []string, needle string) int {
	for i, s := range haystack {
		if s == needle {
			return i
		}
	}
	return 0
}
