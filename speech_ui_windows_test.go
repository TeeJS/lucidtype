//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

// speechUIWindow builds the Settings speech section with stand-in server
// and Language rows, as Settings → Dictation shows it.
func speechUIWindow(t *testing.T, cfg Config) (*speechEngineUI, fyne.Window, []formRow, formRow) {
	t.Helper()
	test.NewApp()
	withConfig(t, cfg)
	server := []formRow{row("Server:", widget.NewEntry()), row("Port:", widget.NewEntry())}
	lang := row("Language:", widget.NewEntry())
	var w fyne.Window
	// Like Settings' relayout: re-measure after lines are shown or hidden.
	relayout := func() {
		if w != nil {
			w.Content().Refresh()
		}
	}
	u := newSpeechEngineUI(cfg, server, lang, relayout)
	t.Cleanup(u.close)
	w = test.NewWindow(container.NewPadded(form(append(append(u.rows(), server...), lang)...)))
	t.Cleanup(w.Close)
	w.Resize(fyne.NewSize(760, 420))
	return u, w, server, lang
}

func fakeEngine(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, f := range []string{speechEngineDLL, speechEngineRuntime} {
		os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644)
	}
	speechEngineFolderOverride = dir
	speechModelsRootOverride = t.TempDir()
	t.Cleanup(func() { speechEngineFolderOverride, speechModelsRootOverride = "", "" })
}

func TestSpeechUIServerShowsOnlyServerRows(t *testing.T) {
	fakeEngine(t)
	u, w, server, lang := speechUIWindow(t, DefaultConfig())
	saveShot(t, w, "speech-server.png")
	if u.local() || !server[0].label.Visible() || !lang.label.Visible() || u.modelRow.label.Visible() {
		t.Fatal("server chosen: server rows and Language shown, model rows hidden")
	}
	if err := u.validate(); err != nil {
		t.Fatalf("server needs no check here: %v", err)
	}
}

func TestSpeechUILocalNotDownloaded(t *testing.T) {
	fakeEngine(t)
	u, w, server, lang := speechUIWindow(t, DefaultConfig())
	u.choice.SetSelected(engineChoiceLocal)
	saveShot(t, w, "speech-local-not-downloaded.png")
	if server[0].label.Visible() || lang.label.Visible() || !u.modelRow.label.Visible() {
		t.Fatal("local chosen: server rows and Language hidden, model rows shown")
	}
	if !u.downloadBtn.Visible() || u.deleteBtn.Visible() || u.cancelBtn.Visible() {
		t.Fatal("not downloaded: only Download shown")
	}
	if u.status.Text != "Not downloaded yet" {
		t.Fatalf("status %q", u.status.Text)
	}
	if u.validate() == nil {
		t.Fatal("Save must be refused with no model downloaded")
	}
	var next Config
	u.apply(&next)
	if next.SpeechEngine != speechEngineLocal || next.SpeechModel != defaultSpeechModel {
		t.Fatalf("apply wrote %q/%q", next.SpeechEngine, next.SpeechModel)
	}
}

func TestSpeechUILocalDownloaded(t *testing.T) {
	fakeEngine(t)
	m := speechModelByID("parakeet-110m-en")
	md := filepath.Join(speechModelsRootOverride, m.Dir)
	os.MkdirAll(md, 0o755)
	for _, f := range m.Files {
		os.WriteFile(filepath.Join(md, f), []byte("x"), 0o644)
	}
	cfg := DefaultConfig()
	cfg.SpeechEngine, cfg.SpeechModel = speechEngineLocal, m.ID
	u, w, _, _ := speechUIWindow(t, cfg)
	saveShot(t, w, "speech-local-downloaded.png")
	if u.downloadBtn.Visible() || !u.deleteBtn.Visible() {
		t.Fatal("downloaded: Delete shown, Download hidden")
	}
	if err := u.validate(); err != nil {
		t.Fatalf("downloaded model refused: %v", err)
	}
}

func TestSpeechUIEngineMissing(t *testing.T) {
	speechEngineFolderOverride = t.TempDir()
	t.Cleanup(func() { speechEngineFolderOverride = "" })
	cfg := DefaultConfig()
	cfg.SpeechEngine = speechEngineLocal
	u, w, _, _ := speechUIWindow(t, cfg)
	saveShot(t, w, "speech-local-engine-missing.png")
	if !u.missingRow.label.Visible() && !u.getBtn.Visible() {
		t.Fatal("missing engine files: the note and its button must show")
	}
	if u.modelRow.label.Visible() {
		t.Fatal("no model choice without the engine")
	}
	if u.validate() == nil {
		t.Fatal("Save must be refused without the engine files")
	}
}
