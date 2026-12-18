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
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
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

	// Codex model dropdown: the models the signed-in ChatGPT account allows.
	codexModel    *widget.Select
	codexModelRow formRow

	// Claude model dropdown. There is ONE Claude model for both Cleanup and
	// Rewrite (one open Claude serves both), so the two tabs' dropdowns are
	// kept in step by linkClaudeModelSelects.
	claudeModel     *widget.Select
	claudeModelRows []formRow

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
	p := &aiPicker{endpointRows: endpointRows}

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

	// Codex model: only models the account allows. A saved model that's no
	// longer allowed is dropped in favour of the first allowed one.
	models := codexModels()
	p.codexModel = widget.NewSelect(models, nil)
	if len(models) > 0 {
		p.codexModel.SetSelectedIndex(0)
		for i, m := range models {
			if m == init.codexModel {
				p.codexModel.SetSelectedIndex(i)
			}
		}
	}
	p.codexModelRow = row("Model:", p.codexModel)

	// Claude model: Haiku, Sonnet or Claude Code's own default.
	labels := make([]string, len(claudeModelChoices))
	for i, c := range claudeModelChoices {
		labels[i] = c.Label
	}
	p.claudeModel = widget.NewSelect(labels, nil)
	p.claudeModel.SetSelectedIndex(claudeModelIndex(init.claudeModel))
	p.claudeModelRows = []formRow{
		row("Model:", p.claudeModel),
		rightRow(narrowHint("(Cleanup and Rewrite share this one Claude model. Haiku answers about as fast as a local AI. Sonnet takes about a third of a second longer and made fewer mistakes in testing.)")),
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
	return p
}

// rows returns all of the picker's form lines, in display order.
func (p *aiPicker) rows() []formRow {
	out := []formRow{row("AI:", p.combo)}
	out = append(out, p.endpointRows...)
	out = append(out, p.owuiRows...)
	out = append(out, p.codexModelRow)
	out = append(out, p.claudeModelRows...)
	return append(out, p.cliNoteRow)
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
	// Hidden until Codex has run once and saved its model list.
	p.codexModelRow.setVisible(b == backendCodex && len(p.codexModel.Options) > 0)
	for _, r := range p.claudeModelRows {
		r.setVisible(b == backendClaude)
	}
	p.cliBox.RemoveAll()
	if c := cliSetupContent(b); c != nil {
		p.cliBox.Add(c)
	}
	p.cliNoteRow.setVisible(len(p.cliBox.Objects) > 0)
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
}
