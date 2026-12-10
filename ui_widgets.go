// ui_widgets.go: small layout helpers shared by the Fyne windows, so the
// window files read like the screen they build.
package main

import (
	"strings"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

// formRow is one line of a two-column form: a label on the left and a field
// on the right. Keeping the pair together lets us hide or show the whole line
// at once (Fyne's form layout skips a line only when BOTH cells are hidden).
type formRow struct {
	label, field fyne.CanvasObject
}

// row makes a labelled form line.
func row(label string, field fyne.CanvasObject) formRow {
	return formRow{label: widget.NewLabel(label), field: field}
}

// rightRow puts an item in the right-hand column only, under the fields —
// used for checkboxes and hints that belong to the lines above them.
func rightRow(field fyne.CanvasObject) formRow {
	return formRow{label: layout.NewSpacer(), field: field}
}

// setVisible shows or hides the whole line.
func (r formRow) setVisible(v bool) {
	for _, o := range []fyne.CanvasObject{r.label, r.field} {
		if v {
			o.Show()
		} else {
			o.Hide()
		}
	}
}

// form lays rows out in two aligned columns (labels | fields). All rows of
// one form share the label column width, so a tab built as one form lines up.
func form(rows ...formRow) *fyne.Container {
	objs := make([]fyne.CanvasObject, 0, len(rows)*2)
	for _, r := range rows {
		objs = append(objs, r.label, r.field)
	}
	return container.New(layout.NewFormLayout(), objs...)
}

// hintWidth is how many characters a full-width hint line holds; hints that
// sit in a form's right-hand column use narrowHintWidth.
const (
	hintWidth       = 92
	narrowHintWidth = 66
)

// hint is an explanatory note — the "(…)" lines under settings — broken into
// lines of at most hintWidth characters.
//
// Why we break the lines ourselves instead of using Fyne's word wrap: a
// word-wrapped label only learns its height after it has been given a width,
// so inside a scrolling tab the first measurement can come out short. Pre-
// broken lines have an exact size from the start, and they keep the window
// from being squeezed narrower than the notes.
func hint(text string) *widget.Label {
	return widget.NewLabel(wrapText(text, hintWidth))
}

// narrowHint is a hint for the right-hand column of a form.
func narrowHint(text string) *widget.Label {
	return widget.NewLabel(wrapText(text, narrowHintWidth))
}

// wrapText breaks text into lines of at most width characters, at spaces.
// Existing line breaks are kept; a single word longer than width gets a line
// of its own rather than being cut.
func wrapText(text string, width int) string {
	var out []string
	for _, para := range strings.Split(text, "\n") {
		line := ""
		for _, word := range strings.Fields(para) {
			switch {
			case line == "":
				line = word
			case utf8.RuneCountInString(line)+1+utf8.RuneCountInString(word) <= width:
				line += " " + word
			default:
				out = append(out, line)
				line = word
			}
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// group is a titled section of a tab (what the old dialog drew as a group
// box): a bold heading over its content.
func group(title string, content ...fyne.CanvasObject) fyne.CanvasObject {
	heading := widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	return container.NewVBox(append([]fyne.CanvasObject{heading}, content...)...)
}

// setShown is Show/Hide as one call.
func setShown(o fyne.CanvasObject, v bool) {
	if v {
		o.Show()
	} else {
		o.Hide()
	}
}

// modifierChecks is the Ctrl / Alt / Shift / Win checkbox row of a hotkey.
type modifierChecks struct {
	ctrl, alt, shift, win *widget.Check
}

// newModifierChecks builds the row, ticking the modifiers in `current`.
func newModifierChecks(current []string) *modifierChecks {
	has := map[string]bool{}
	for _, m := range current {
		has[m] = true
	}
	mk := func(name string) *widget.Check {
		c := widget.NewCheck(modifierLabel(name), nil) // Option/Cmd on a Mac
		c.SetChecked(has[name])
		return c
	}
	return &modifierChecks{ctrl: mk("Ctrl"), alt: mk("Alt"), shift: mk("Shift"), win: mk("Win")}
}

// box is the row as one widget.
func (m *modifierChecks) box() fyne.CanvasObject {
	return container.NewHBox(m.ctrl, m.alt, m.shift, m.win)
}

// selected returns the ticked modifiers in config order (Ctrl, Alt, Shift, Win).
func (m *modifierChecks) selected() []string {
	var out []string
	for _, p := range []struct {
		c    *widget.Check
		name string
	}{{m.ctrl, "Ctrl"}, {m.alt, "Alt"}, {m.shift, "Shift"}, {m.win, "Win"}} {
		if p.c.Checked {
			out = append(out, p.name)
		}
	}
	return out
}

// newKeySelect is the hotkey "Key" dropdown, preselected to `current`.
func newKeySelect(current string) *widget.Select {
	s := widget.NewSelect(AllowedKeys, nil)
	s.SetSelectedIndex(indexOf(AllowedKeys, current))
	return s
}

// indexOf returns the position of needle in haystack, or 0 if not found.
// Used to preselect dropdowns from the current config string.
func indexOf(haystack []string, needle string) int {
	for i, s := range haystack {
		if s == needle {
			return i
		}
	}
	return 0
}

// newPromptBox is a multi-line, word-wrapped text box about five lines tall
// (the old dialog's 90-pixel prompt boxes).
func newPromptBox(text string) *widget.Entry {
	e := widget.NewMultiLineEntry()
	e.Wrapping = fyne.TextWrapWord
	e.SetMinRowsVisible(5)
	e.SetText(toLF(text))
	return e
}

// newPasswordEntry is a masked one-line field pre-filled with text.
func newPasswordEntry(text string) *widget.Entry {
	e := widget.NewPasswordEntry()
	e.SetText(text)
	return e
}

// newEntry is a one-line field pre-filled with text.
func newEntry(text string) *widget.Entry {
	e := widget.NewEntry()
	e.SetText(text)
	return e
}
