package main

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// saveShot writes a picture of the window when LUCIDTYPE_UI_SHOTS names a
// folder, so a person (or an agent) can look at what the test built.
func saveShot(t *testing.T, w fyne.Window, name string) {
	t.Helper()
	dir := os.Getenv("LUCIDTYPE_UI_SHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, w.Canvas().Capture()); err != nil {
		t.Fatal(err)
	}
}

// rememberCodexModels plants an answer as if Codex had just been asked.
func rememberCodexModels(t *testing.T, models []string) {
	t.Helper()
	resetCodexModelList(t, func() ([]string, error) { return models, nil })
	c := &codexModelList
	c.Lock()
	c.models, c.at, c.have = models, c.now(), true
	c.Unlock()
}

func TestAIPickerCodexSavedModelNotAllowed(t *testing.T) {
	test.NewApp()
	rememberCodexModels(t, []string{"gpt-6-astra", "gpt-5.6-luna"})

	// T.J.'s real case: gpt-6.2-sol saved, the installed Codex allows two others.
	p := newAIPicker(func() {}, aiPickerInit{backend: backendCodex, codexModel: "gpt-6.2-sol"}, nil)
	w := test.NewWindow(container.NewPadded(form(p.rows()...)))
	defer w.Close()
	w.Resize(fyne.NewSize(760, 300))
	saveShot(t, w, "settings-codex-saved-model-not-allowed.png")

	want := []string{codexDefaultModelLabel, "gpt-6-astra", "gpt-5.6-luna"}
	if strings.Join(p.codexModel.Options, ",") != strings.Join(want, ",") {
		t.Fatalf("dropdown offers %q, want %q", p.codexModel.Options, want)
	}
	if p.codexModel.Selected != codexDefaultModelLabel {
		t.Errorf("a saved model Codex doesn't allow should show as %q, got %q", codexDefaultModelLabel, p.codexModel.Selected)
	}
	if !p.codexModelRow.field.Visible() || !p.codexSavedHintRow.field.Visible() {
		t.Error("the model line and the 'saved model isn't allowed' line must both show")
	}
	if !strings.Contains(p.codexSavedHint.Text, "gpt-6.2-sol") {
		t.Errorf("the hint must name the saved model: %q", p.codexSavedHint.Text)
	}
	if p.codexModelValue() != "" {
		t.Errorf("saving now stores Codex's own default (\"\"), got %q", p.codexModelValue())
	}

	// Picking a model: it is what gets saved, and the hint has done its job.
	p.codexModel.SetSelected("gpt-5.6-luna")
	if p.codexModelValue() != "gpt-5.6-luna" {
		t.Errorf("picked model not returned: %q", p.codexModelValue())
	}
	if p.codexSavedHintRow.field.Visible() {
		t.Error("the hint should go once the user picks a model")
	}
}

func TestAIPickerCodexSavedModelAllowed(t *testing.T) {
	test.NewApp()
	rememberCodexModels(t, []string{"gpt-6-astra", "gpt-5.6-luna"})
	p := newAIPicker(func() {}, aiPickerInit{backend: backendCodex, codexModel: "gpt-5.6-luna"}, nil)
	if p.codexModel.Selected != "gpt-5.6-luna" || p.codexModelValue() != "gpt-5.6-luna" {
		t.Errorf("saved, allowed model should stay selected: %q", p.codexModel.Selected)
	}
	if p.codexSavedHintRow.field.Visible() {
		t.Error("no hint when the saved model is allowed")
	}
	// Another AI picked: no Codex lines at all.
	p.combo.SetSelectedIndex(backendIndex(backendClaude))
	if p.codexModelRow.field.Visible() || p.codexHintRow.field.Visible() {
		t.Error("Codex's lines must hide when another AI is picked")
	}
}

func TestAIPickerCodexNoListKeepsSavedModel(t *testing.T) {
	test.NewApp()
	// Codex missing, or `codex debug models` failed: no list.
	resetCodexModelList(t, func() ([]string, error) { return nil, errors.New("no codex") })
	laidOut := make(chan struct{}, 4)
	p := newAIPicker(func() { laidOut <- struct{}{} }, aiPickerInit{backend: backendCodex, codexModel: "gpt-6.2-sol"}, nil)
	select {
	case <-laidOut: // the background ask came back and the picker refreshed
	case <-time.After(5 * time.Second):
		t.Fatal("the picker never heard back about the model list")
	}
	if p.codexModelRow.field.Visible() {
		t.Error("with no list there is nothing to choose from: the model line must stay hidden")
	}
	if p.codexModelValue() != "gpt-6.2-sol" {
		t.Errorf("Save must not wipe the saved model when there is no list, got %q", p.codexModelValue())
	}
}

// findButton looks through a window's content for a button with this label.
func findButton(o fyne.CanvasObject, label string) *widget.Button {
	switch v := o.(type) {
	case *widget.Button:
		if v.Text == label {
			return v
		}
	case *fyne.Container:
		for _, c := range v.Objects {
			if b := findButton(c, label); b != nil {
				return b
			}
		}
	}
	return nil
}

func TestReviewWindowShowsCodexDefaultModelNotice(t *testing.T) {
	oldApp, oldOpen, oldCfg := fyneApp, failureOpenTabFn, appConfig.Load()
	fyneApp = test.NewApp()
	fyneApp.Settings().SetTheme(lucidTheme{theme.DefaultTheme()}) // as runUI does
	cfg := Config{}                                               // the window reads the live config (is a custom prompt set?)
	appConfig.Store(&cfg)
	var opened []string
	failureOpenTabFn = func(tab string) { opened = append(opened, tab) }
	t.Cleanup(func() {
		fyneApp, failureOpenTabFn = oldApp, oldOpen
		appConfig.Store(oldCfg)
		setTransformNoticeSink(nil)
	})

	n := codexDefaultModelNotice("gpt-6.2-sol", "Cleanup")
	transformed := make(chan struct{}, 1)
	// What CLICleaner.Clean does when the saved model was refused: post the
	// notice, then return the answer as usual.
	transform := func(option, text string) (string, error) {
		postTransformNotice(n)
		defer func() { transformed <- struct{}{} }()
		return "I think we should have gone to the meeting yesterday.", nil
	}
	finished := make(chan struct{}, 1)
	buildReviewWindow("um so i think we should of went to the the meeting yesterday", "cleanup",
		transform, *new(sourceApp), func(bool, string) { finished <- struct{}{} })

	select {
	case <-transformed:
	case <-time.After(5 * time.Second):
		t.Fatal("the transform never ran")
	}
	wins := fyneApp.Driver().AllWindows()
	if len(wins) == 0 {
		t.Fatal("no review window")
	}
	w := wins[len(wins)-1]

	// The notice and the result both arrive through fyne.Do; give them a moment.
	var btn *widget.Button
	for i := 0; i < 100 && btn == nil; i++ {
		time.Sleep(20 * time.Millisecond)
		btn = findButton(w.Content(), n.Button)
		if btn != nil && !btn.Visible() {
			btn = nil
		}
	}
	if btn == nil {
		t.Fatalf("the review window must show a %q button", n.Button)
	}
	saveShot(t, w, "review-codex-default-model.png")

	// The button takes the user to the setting.
	test.Tap(btn)
	if len(opened) != 1 || opened[0] != "Cleanup" {
		t.Fatalf("the button must open Settings on the Cleanup tab, got %q", opened)
	}
	w.Close()
}
