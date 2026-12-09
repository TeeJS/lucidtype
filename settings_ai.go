// settings_ai.go: the "AI" picker shown on the Cleanup and Rewrite tabs.
//
// One dropdown chooses which AI does the work (see cleaner_cli.go). Under it,
// only the fields that AI needs are shown:
//   - OpenAI-compatible endpoint: endpoint URL, model, API key, "think" box
//   - Open WebUI: address, API key, model
//   - Claude / Codex / Copilot: no fields — a note saying what to install
//     and how to sign in, because those use the CLI's own sign-in.
package main

import (
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

// aiPicker holds one tab's AI widgets.
type aiPicker struct {
	combo                       *walk.ComboBox
	endpointBox, owuiBox        *walk.Composite
	cliNote                     *walk.Label
	owuiURL, owuiKey, owuiModel *walk.LineEdit
}

// aiPickerInit is the saved state a tab's picker starts from.
type aiPickerInit struct {
	backend                     string
	owuiURL, owuiKey, owuiModel string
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
		return "Uses your Claude Pro or Max plan through Claude Code — no API key needed.\r\n" +
			"1. Install Claude Code (claude.com/claude-code).\r\n" +
			"2. Run claude once in a terminal and sign in.\r\n" +
			"Optional: a token from \"claude setup-token\" goes on the General tab."
	case backendCodex:
		return "Uses your ChatGPT plan through OpenAI's Codex CLI — no API key needed.\r\n" +
			"1. Install it: npm install -g @openai/codex\r\n" +
			"2. Run codex once in a terminal and sign in with ChatGPT."
	case backendCopilot:
		return "Uses your GitHub Copilot plan through the Copilot CLI — no API key needed.\r\n" +
			"1. Install it: winget install GitHub.Copilot\r\n" +
			"2. Run copilot once in a terminal and sign in with GitHub."
	}
	return ""
}

// selected returns the backend ID currently picked.
func (p *aiPicker) selected() string {
	i := p.combo.CurrentIndex()
	if i < 0 || i >= len(backendChoices) {
		return backendEndpoint
	}
	return backendChoices[i].ID
}

// refresh shows only the widgets the picked AI uses.
func (p *aiPicker) refresh() {
	b := p.selected()
	p.endpointBox.SetVisible(b == backendEndpoint)
	p.owuiBox.SetVisible(b == backendOWUI)
	note := cliSetupNote(b)
	p.cliNote.SetText(note)
	p.cliNote.SetVisible(note != "")
}

// widgets builds the picker. endpointFields are the tab's existing
// endpoint widgets, which move inside the endpoint-only box.
func (p *aiPicker) widgets(init aiPickerInit, endpointFields []Widget) []Widget {
	b := normalizeBackend(init.backend)
	return []Widget{
		Label{Text: "AI:"},
		ComboBox{
			AssignTo:              &p.combo,
			Model:                 backendLabels(),
			CurrentIndex:          backendIndex(b),
			OnCurrentIndexChanged: func() { p.refresh() },
		},
		Composite{
			AssignTo:   &p.endpointBox,
			ColumnSpan: 2,
			Visible:    b == backendEndpoint,
			Layout:     Grid{Columns: 2, MarginsZero: true},
			Children:   endpointFields,
		},
		Composite{
			AssignTo:   &p.owuiBox,
			ColumnSpan: 2,
			Visible:    b == backendOWUI,
			Layout:     Grid{Columns: 2, MarginsZero: true},
			Children: []Widget{
				Label{Text: "Open WebUI address:"},
				LineEdit{AssignTo: &p.owuiURL, Text: init.owuiURL, CueBanner: "http://your-server:3000"},
				Label{Text: "API key:"},
				LineEdit{AssignTo: &p.owuiKey, Text: init.owuiKey, PasswordMode: true},
				Label{Text: "Model:"},
				LineEdit{AssignTo: &p.owuiModel, Text: init.owuiModel, CueBanner: "model ID as listed in Open WebUI"},
				Label{Text: "(API key: in Open WebUI, Settings → Account → API keys.)", ColumnSpan: 2},
			},
		},
		Label{
			AssignTo:   &p.cliNote,
			ColumnSpan: 2,
			Visible:    cliSetupNote(b) != "",
			Text:       cliSetupNote(b),
		},
	}
}

// concatWidgets joins widget lists, so the AI picker's widgets sit directly
// in a tab's own grid (aligned with the other fields) instead of a nested one.
func concatWidgets(parts ...[]Widget) []Widget {
	var out []Widget
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}
