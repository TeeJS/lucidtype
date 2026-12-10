// ui_aipicker.go: the "AI" picker shown on the Cleanup and Rewrite tabs.
//
// One dropdown chooses which AI does the work (see cleaner_cli.go). Under it,
// only the fields that AI needs are shown:
//   - OpenAI-compatible endpoint: endpoint URL, model, API key, "think" box
//   - Open WebUI: address, API key, model
//   - Claude / Codex / Copilot: no fields — a note saying what to install
//     and how to sign in, because those use the CLI's own sign-in.
//
// The picker's lines sit directly in the tab's own form (aligned with the
// hotkey and timeout lines) instead of a nested box.
package main

import (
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

	// The setup note for the CLI-based AIs.
	cliNote    *widget.Label
	cliNoteRow formRow
}

// aiPickerInit is the saved state a tab's picker starts from.
type aiPickerInit struct {
	backend                     string
	owuiURL, owuiKey, owuiModel string
	codexModel                  string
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

// cliSetupNote tells the user what a CLI backend needs. Shown instead of
// fields, so nothing on screen is irrelevant to the chosen AI.
func cliSetupNote(backend string) string {
	switch backend {
	case backendClaude:
		return "Uses your Claude Pro or Max plan through Claude Code — no API key needed.\n" +
			"1. Install Claude Code (claude.com/claude-code).\n" +
			"2. Run claude once in a terminal and sign in.\n" +
			"Optional: a token from \"claude setup-token\" goes on the General tab."
	case backendCodex:
		return "Uses your ChatGPT plan through OpenAI's Codex CLI — no API key needed.\n" +
			"1. Install it: npm install -g @openai/codex\n" +
			"2. Run codex once in a terminal and sign in with ChatGPT."
	case backendCopilot:
		return "Uses your GitHub Copilot plan through the Copilot CLI — no API key needed.\n" +
			"1. Install it: winget install GitHub.Copilot\n" +
			"2. Run copilot once in a terminal and sign in with GitHub."
	}
	return ""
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

	p.cliNote = widget.NewLabel("")
	p.cliNoteRow = rightRow(p.cliNote)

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
	note := cliSetupNote(b)
	p.cliNote.SetText(wrapText(note, narrowHintWidth))
	p.cliNoteRow.setVisible(note != "")
}
