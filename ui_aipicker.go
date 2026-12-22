// ui_aipicker.go: the "AI" picker shown on the Cleanup and Rewrite tabs.
//
// One dropdown chooses which AI does the work (see cleaner_cli.go). Under it,
// only the fields that AI needs are shown:
//   - OpenAI-compatible endpoint: endpoint URL, model, API key, "think" box
//   - Open WebUI: address, API key, model
//   - Claude / Codex / Copilot: a note saying what to install and how to
//     sign in, because those use the CLI's own sign-in. Claude and Codex
//     also get a model dropdown.
//
// The picker's lines sit directly in the tab's own form (aligned with the
// hotkey and timeout lines) instead of a nested box.
package main

import (
	"fmt"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// aiPicker holds one tab's AI widgets.
type aiPicker struct {
	combo *widget.Select

	// Lines shown only for the OpenAI-compatible endpoint. The tab owns the
	// field widgets themselves (it reads them on Save); the picker only
	// decides whether their lines are visible.
	endpointRows []formRow

	// Open WebUI lines and fields.
	owuiRows                    []formRow
	owuiURL, owuiKey, owuiModel *widget.Entry

	// Codex model dropdown: "Codex's own default", then the models the
	// installed Codex allows (asked in the background, see codex_models.go).
	codexModel    *widget.Select
	codexModelRow formRow
	codexHintRow  formRow
	// codexSavedHint says so when the saved model isn't one Codex allows.
	codexSavedHint    *widget.Label
	codexSavedHintRow formRow
	// savedCodexModel is the model in config.json when the picker opened.
	// codexAsked: the list has been requested. codexListed: a real list
	// arrived and is in the dropdown (until then Save keeps the saved model).
	savedCodexModel string
	codexAsked      bool
	codexListed     bool
	onLayoutChange  func()
	win             func() fyne.Window

	// Claude model dropdown. There is ONE Claude model for both Cleanup and
	// Rewrite (one open Claude serves both), so the two tabs' dropdowns are
	// kept in step by linkClaudeModelSelects.
	claudeModel     *widget.Select
	claudeModelRows []formRow
	// The optional Claude token, also one for both tabs.
	claudeToken *widget.Entry

	// The setup note for the CLI-based AIs.
	cliBox     *fyne.Container
	cliNoteRow formRow
}

// aiPickerInit is the saved state a tab's picker starts from.
type aiPickerInit struct {
	backend                     string
	owuiURL, owuiKey, owuiModel string
	codexModel                  string
	claudeModel                 string
	claudeToken                 string
	// win is the window the setup steps open over.
	win func() fyne.Window
}

func backendLabels() []string {
	out := make([]string, len(backendChoices))
	for i, c := range backendChoices {
		out[i] = c.Label
	}
	return out
}

func backendIndex(id string) int {
	id = normalizeBackend(id)
	for i, c := range backendChoices {
		if c.ID == id {
			return i
		}
	}
	return 0
}

// newAIPicker builds the picker. endpointRows are the tab's own endpoint
// lines (endpoint / model / key / think), which show only for that AI.
// onLayoutChange runs after each switch (the tab re-measures itself).
func newAIPicker(onLayoutChange func(), init aiPickerInit, endpointRows []formRow) *aiPicker {
	p := &aiPicker{endpointRows: endpointRows, savedCodexModel: init.codexModel, onLayoutChange: onLayoutChange, win: init.win}

	p.owuiURL = newEntry(init.owuiURL)
	p.owuiURL.SetPlaceHolder("http://your-server:3000")
	p.owuiKey = newPasswordEntry(init.owuiKey)
	p.owuiModel = newEntry(init.owuiModel)
	p.owuiModel.SetPlaceHolder("model ID as listed in Open WebUI")
	p.owuiRows = []formRow{
		row("Open WebUI address:", p.owuiURL),
		row("API key:", p.owuiKey),
		row("Model:", p.owuiModel),
		rightRow(narrowHint("(API key: in Open WebUI, Settings → Account → API keys.)")),
	}

	// Codex model. The list is filled in by setCodexModels: right away if
	// Codex was asked recently, otherwise a moment after Codex is picked
	// (refresh asks in the background, so Settings never waits on Codex).
	p.codexModel = widget.NewSelect([]string{codexDefaultModelLabel}, nil)
	p.codexModel.SetSelectedIndex(0)
	p.codexModelRow = row("Model:", p.codexModel)
	p.codexHintRow = rightRow(narrowHint("(The models your installed Codex allows.)"))
	p.codexSavedHint = widget.NewLabel("")
	p.codexSavedHintRow = rightRow(p.codexSavedHint)
	if models, ok := codexModelsCached(); ok {
		p.codexAsked = true
		p.setCodexModels(models)
	}

	// Claude model: Haiku, Sonnet or Claude Code's own default.
	labels := make([]string, len(claudeModelChoices))
	for i, c := range claudeModelChoices {
		labels[i] = c.Label
	}
	p.claudeModel = widget.NewSelect(labels, nil)
	p.claudeModel.SetSelectedIndex(claudeModelIndex(init.claudeModel))
	p.claudeModelRows = []formRow{
		row("Model:", p.claudeModel),
		rightRow(narrowHint("(Shared by Cleanup and Rewrite. Haiku is fastest; Sonnet makes fewer mistakes.)")),
	}
	p.claudeToken = newPasswordEntry(init.claudeToken)
	if p.win != nil { // Settings only; first-run setup doesn't ask for one
		p.claudeModelRows = append(p.claudeModelRows,
			row("Claude token:", p.claudeToken),
			rightRow(narrowHint("(Optional. Blank uses Claude Code's own sign-in.)")),
		)
	}

	p.cliBox = container.NewStack()
	p.cliNoteRow = rightRow(p.cliBox)

	p.combo = widget.NewSelect(backendLabels(), nil)
	p.combo.SetSelectedIndex(backendIndex(init.backend))
	// Hook the change handler AFTER the initial selection, then apply the
	// visibility once for the starting choice.
	p.refresh()
	p.combo.OnChanged = func(string) {
		p.refresh()
		onLayoutChange()
	}
	// Once the user picks a model themselves, the "your saved model isn't
	// allowed" line has done its job.
	p.codexModel.OnChanged = func(string) {
		if p.codexSavedHint.Text != "" {
			p.codexSavedHint.SetText("")
			p.refresh()
			onLayoutChange()
		}
	}
	return p
}

// rows returns all of the picker's form lines, in display order.
func (p *aiPicker) rows() []formRow {
	out := []formRow{row("AI:", p.combo)}
	out = append(out, p.endpointRows...)
	out = append(out, p.owuiRows...)
	out = append(out, p.codexModelRow, p.codexHintRow, p.codexSavedHintRow)
	out = append(out, p.claudeModelRows...)
	return append(out, p.cliNoteRow)
}

// showSetup opens the install and sign-in steps for one of the CLI-based AIs.
func (p *aiPicker) showSetup(backend string) {
	c := cliSetupContent(backend)
	if c == nil || p.win() == nil {
		return
	}
	box := container.NewVBox(c)
	if backend == backendClaude {
		box.Add(widget.NewLabel(wrapText("To use a token instead, run \"claude setup-token\" in the same window and paste what it prints into Claude token.", narrowHintWidth)))
	}
	d := dialog.NewCustom("How to set up", "Close", container.NewVScroll(box), p.win())
	d.Resize(fyne.NewSize(640, 480))
	d.Show()
}

// selected returns the backend ID currently picked.
func (p *aiPicker) selected() string {
	i := p.combo.SelectedIndex()
	if i < 0 || i >= len(backendChoices) {
		return backendEndpoint
	}
	return backendChoices[i].ID
}

// refresh shows only the lines the picked AI uses.
func (p *aiPicker) refresh() {
	b := p.selected()
	for _, r := range p.endpointRows {
		r.setVisible(b == backendEndpoint)
	}
	for _, r := range p.owuiRows {
		r.setVisible(b == backendOWUI)
	}
	// The model line shows once Codex has told us its models. The first time
	// Codex is the picked AI, ask it (in the background).
	if b == backendCodex && !p.codexAsked {
		p.codexAsked = true
		loadCodexModels(func(models []string) {
			fyne.Do(func() {
				p.setCodexModels(models)
				p.refresh()
				p.onLayoutChange()
			})
		})
	}
	p.codexModelRow.setVisible(b == backendCodex && p.codexListed)
	p.codexHintRow.setVisible(b == backendCodex && p.codexListed)
	p.codexSavedHintRow.setVisible(b == backendCodex && p.codexListed && p.codexSavedHint.Text != "")
	for _, r := range p.claudeModelRows {
		r.setVisible(b == backendClaude)
	}
	p.cliBox.RemoveAll()
	if _, ok := cliSetupSteps(b); ok {
		if p.win == nil { // first-run setup: the steps stay on the page
			p.cliBox.Add(cliSetupContent(b))
		} else {
			p.cliBox.Add(container.NewHBox(widget.NewButton("How to set up…", func() { p.showSetup(b) })))
		}
	}
	p.cliNoteRow.setVisible(len(p.cliBox.Objects) > 0)
}

// codexDefaultModelLabel is the first choice in the Codex model dropdown:
// no model named, so Codex uses its own default. Saved as "" in config.json.
const codexDefaultModelLabel = "Codex's own default"

// setCodexModels fills the dropdown with what Codex allows (Fyne thread).
// The saved model is selected if Codex still allows it; if not, "Codex's
// own default" is, which is also what a request would fall back to. An
// empty list (Codex missing, or it didn't answer) leaves the line hidden and
// the saved model untouched.
func (p *aiPicker) setCodexModels(models []string) {
	if len(models) == 0 {
		return
	}
	want := p.savedCodexModel
	if p.codexListed {
		want = p.codexModelValue() // keep what the user picked meanwhile
	}
	p.codexModel.Options = append([]string{codexDefaultModelLabel}, models...)
	p.codexListed = true
	p.codexModel.SetSelectedIndex(0)
	found := want == ""
	for i, m := range models {
		if m == want {
			p.codexModel.SetSelectedIndex(i + 1)
			found = true
		}
	}
	p.codexModel.Refresh()
	// The saved model is no longer offered: say why the dropdown shows
	// something else, right under it. (Pre-wrapped like every hint here:
	// word-wrapped labels mis-measure inside the tab's scroll area.)
	p.codexSavedHint.SetText("")
	if !found {
		p.codexSavedHint.SetText(wrapText(fmt.Sprintf(
			"(Your saved model, %s, isn't one your installed Codex allows, so Codex's own default is used. Pick one above to change that.)",
			want), narrowHintWidth))
	}
}

// codexModelValue is the Codex model to save: "" for Codex's own default.
// Until a real list has arrived the saved model is returned unchanged, so
// pressing Save while Codex is still answering (or when Codex isn't
// installed) can't wipe it.
func (p *aiPicker) codexModelValue() string {
	if !p.codexListed {
		return p.savedCodexModel
	}
	if p.codexModel.Selected == codexDefaultModelLabel {
		return ""
	}
	return p.codexModel.Selected
}

// claudeModelIndex is the dropdown position of a saved Claude model.
func claudeModelIndex(id string) int {
	id = normalizeClaudeModel(id)
	for i, c := range claudeModelChoices {
		if c.ID == id {
			return i
		}
	}
	return 0
}

// selectedClaudeModel returns the Claude model ID currently picked.
func (p *aiPicker) selectedClaudeModel() string {
	i := p.claudeModel.SelectedIndex()
	if i < 0 || i >= len(claudeModelChoices) {
		return claudeModelHaiku
	}
	return claudeModelChoices[i].ID
}

// linkClaudeModelSelects keeps the two tabs' Claude model dropdowns showing
// the same choice: changing one changes the other. (The index check stops
// the two from calling each other forever.)
func linkClaudeModelSelects(a, b *aiPicker) {
	mirror := func(from, to *aiPicker) {
		from.claudeModel.OnChanged = func(string) {
			if i := from.claudeModel.SelectedIndex(); i != to.claudeModel.SelectedIndex() {
				to.claudeModel.SetSelectedIndex(i)
			}
		}
	}
	mirror(a, b)
	mirror(b, a)
	// SetText only when different, so the two don't call each other forever.
	mirrorToken := func(from, to *aiPicker) {
		from.claudeToken.OnChanged = func(s string) {
			if to.claudeToken.Text != s {
				to.claudeToken.SetText(s)
			}
		}
	}
	mirrorToken(a, b)
	mirrorToken(b, a)
}
