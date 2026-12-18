//go:build windows

// speech_ui_windows.go: the "Speech to text" section at the top of
// Settings → Dictation on Windows. Choose the speech server (as before) or
// "On this PC"; for "On this PC", pick a model, download it (with progress,
// Cancel, and Delete), and see whether it's loaded. Only the lines for the
// chosen engine are shown.
package main

import (
	"errors"
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

const (
	engineChoiceServer = "A speech-to-text server"
	engineChoiceLocal  = "On this PC (no server needed)"
)

// lucidTypeReleasesURL: where to get LucidType again when the engine files
// are missing next to the exe.
const lucidTypeReleasesURL = "https://github.com/TeeJS/lucidtype/releases/latest"

type speechEngineUI struct {
	choice      *widget.Select
	model       *widget.Select
	info        *widget.Label
	status      *widget.Label
	progress    *widget.ProgressBar
	downloadBtn *widget.Button
	cancelBtn   *widget.Button
	deleteBtn   *widget.Button
	missing     *widget.Label
	getBtn      *widget.Button

	choiceRow, modelRow, infoRow, statusRow, progressRow, missingRow formRow
	serverRows                                                       []formRow
	langRow                                                          formRow
	relayout                                                         func()
	saved                                                            Config // the config Settings opened with
}

func newSpeechEngineUI(current Config, serverRows []formRow, langRow formRow, relayout func()) *speechEngineUI {
	u := &speechEngineUI{
		info:       widget.NewLabel(""),
		status:     widget.NewLabel(""),
		progress:   widget.NewProgressBar(),
		missing:    widget.NewLabel(""),
		serverRows: serverRows,
		langRow:    langRow,
		relayout:   relayout,
		saved:      current,
	}
	labels := make([]string, len(speechModels))
	for i, m := range speechModels {
		labels[i] = m.Label
	}
	// The callbacks are set after the initial selections: update() needs
	// every widget built first.
	u.model = widget.NewSelect(labels, nil)
	u.model.SetSelectedIndex(indexOfModel(speechModelByID(current.SpeechModel).ID))
	u.downloadBtn = widget.NewButton("Download", func() {
		startSpeechDownload(u.selectedModel().ID, false)
	})
	u.cancelBtn = widget.NewButton("Cancel", cancelSpeechDownload)
	u.deleteBtn = widget.NewButton("Delete", u.confirmDelete)
	u.getBtn = widget.NewButton("Download LucidType", func() { openURL(lucidTypeReleasesURL) })

	u.choice = widget.NewSelect([]string{engineChoiceServer, engineChoiceLocal}, nil)
	u.choiceRow = row("Speech to text:", u.choice)
	u.modelRow = row("Model:", u.model)
	u.infoRow = rightRow(u.info)
	u.statusRow = rightRow(container.NewHBox(u.downloadBtn, u.cancelBtn, u.deleteBtn, u.status))
	u.progressRow = rightRow(u.progress)
	u.missingRow = rightRow(container.NewVBox(u.missing, container.NewHBox(u.getBtn)))
	if usesLocalSpeech(current) {
		u.choice.SetSelected(engineChoiceLocal)
	} else {
		u.choice.SetSelected(engineChoiceServer)
	}
	u.model.OnChanged = func(string) { u.update() }
	u.choice.OnChanged = func(string) { u.update() }

	lsMu.Lock()
	lsListener = func(localSpeechStatus) { u.update() }
	lsMu.Unlock()
	dlMu.Lock()
	dlListener = func(speechDownloadStatus) { u.update() }
	dlMu.Unlock()
	u.update()
	return u
}

func indexOfModel(id string) int {
	for i, m := range speechModels {
		if m.ID == id {
			return i
		}
	}
	return 0
}

func (u *speechEngineUI) local() bool { return u.choice.Selected == engineChoiceLocal }

func (u *speechEngineUI) selectedModel() speechModel {
	i := u.model.SelectedIndex()
	if i < 0 {
		i = 0
	}
	return speechModels[i]
}

func (u *speechEngineUI) title() string { return "Speech to text" }

func (u *speechEngineUI) rows() []formRow {
	return []formRow{u.choiceRow, u.missingRow, u.modelRow, u.infoRow, u.statusRow, u.progressRow}
}

// update shows the lines for the chosen engine and the model's state.
// Runs on Fyne's thread.
func (u *speechEngineUI) update() {
	local := u.local()
	for _, r := range u.serverRows {
		r.setVisible(!local)
	}
	// Parakeet detects the language itself; the Language box is the server's.
	u.langRow.setVisible(!local)

	missing := speechEngineMissing()
	u.missingRow.setVisible(local && len(missing) > 0)
	u.missing.SetText(wrapText("The speech engine files aren't in LucidType's folder, so this can't work yet. "+
		"Download LucidType again (the installer, or the portable zip with all three files) and run it from there.", narrowHintWidth))
	showModel := local && len(missing) == 0
	for _, r := range []formRow{u.modelRow, u.infoRow, u.statusRow} {
		r.setVisible(showModel)
	}

	m := u.selectedModel()
	u.info.SetText(wrapText(fmt.Sprintf("%s. Uses about %d MB of memory while turned on; nothing while off.", m.Langs, m.MemoryMB), narrowHintWidth))

	dl := currentSpeechDownload()
	installed := speechModelInstalled(speechModelsRoot(), m)
	downloadingThis := dl.Running && dl.ModelID == m.ID
	u.progressRow.setVisible(showModel && downloadingThis)
	if downloadingThis && dl.Total > 0 {
		u.progress.SetValue(float64(dl.Done) / float64(dl.Total))
	}
	setShown(u.downloadBtn, !installed && !downloadingThis)
	if dl.Running {
		u.downloadBtn.Disable() // one download at a time
	} else {
		u.downloadBtn.Enable()
	}
	setShown(u.cancelBtn, downloadingThis)
	setShown(u.deleteBtn, installed)

	st := currentLocalSpeechStatus()
	savedHere := usesLocalSpeech(currentConfig()) && speechModelByID(currentConfig().SpeechModel).ID == m.ID
	switch {
	case downloadingThis:
		u.status.SetText(fmt.Sprintf("Downloading… %d of %d MB", dl.Done>>20, dl.Total>>20))
	case dl.Running:
		u.status.SetText("Not downloaded. (Another model is downloading.)")
	case !installed && dl.ModelID == m.ID && dl.Err != "":
		u.status.SetText(wrapText("Download failed: "+dl.Err, 50))
	case !installed:
		u.status.SetText("Not downloaded yet")
	case savedHere && st.ModelID == m.ID && st.State == localSpeechReady:
		u.status.SetText("Ready")
	case savedHere && st.ModelID == m.ID && st.State == localSpeechLoading:
		u.status.SetText("Loading the model…")
	case savedHere && st.ModelID == m.ID && st.State == localSpeechFailed:
		u.status.SetText(wrapText("Problem: "+st.Err, 50))
	default:
		u.status.SetText("Downloaded. Press Save to use it.")
	}
	if u.relayout != nil {
		u.relayout()
	}
}

// confirmDelete deletes the selected model after a yes. If it's the one in
// use, it's unloaded first.
func (u *speechEngineUI) confirmDelete() {
	m := u.selectedModel()
	if settingsWin == nil {
		return
	}
	dialog.ShowConfirm("Delete the speech model?",
		wrapText(fmt.Sprintf("This deletes %s from this PC (%d MB). You can download it again later.", m.Label, m.Size>>20), 60),
		func(yes bool) {
			if !yes {
				return
			}
			go func() {
				lsMu.Lock()
				inUse := lsLoaded == m.ID || lsWant == m.ID
				if inUse {
					lsWant = ""
				}
				lsMu.Unlock()
				if inUse {
					syncLocalSpeech() // unloads it (takes callMu itself)
				}
				callMu.Lock() // nothing may be reading the files while they go
				err := removeSpeechModel(speechModelsRoot(), m)
				callMu.Unlock()
				fyne.Do(func() {
					if err != nil {
						u.status.SetText(wrapText("Couldn't delete it: "+err.Error(), 50))
						return
					}
					u.update()
				})
			}()
		}, settingsWin)
}

// validate: "On this PC" needs the engine files and a model that is
// downloaded or downloading.
func (u *speechEngineUI) validate() error {
	if !u.local() {
		return nil
	}
	if len(speechEngineMissing()) > 0 {
		return errors.New("The speech engine files aren't in LucidType's folder. Download LucidType again, or choose A speech-to-text server.")
	}
	m := u.selectedModel()
	dl := currentSpeechDownload()
	if !speechModelInstalled(speechModelsRoot(), m) && !(dl.Running && dl.ModelID == m.ID) {
		return errors.New("Press Download to get the speech model first, or choose A speech-to-text server.")
	}
	return nil
}

// apply writes the choice into the config being saved.
func (u *speechEngineUI) apply(next *Config) {
	if u.local() {
		next.SpeechEngine = speechEngineLocal
		next.SpeechModel = u.selectedModel().ID
	} else {
		next.SpeechEngine = ""
	}
}

// close stops listening for status changes (the window is gone).
func (u *speechEngineUI) close() {
	lsMu.Lock()
	lsListener = nil
	lsMu.Unlock()
	dlMu.Lock()
	dlListener = nil
	dlMu.Unlock()
}
