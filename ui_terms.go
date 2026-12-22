// ui_terms.go: the Terms tab of Settings: every name or term and how it comes
// out wrong, editable in place, plus CSV import. Like the rest of Settings,
// nothing is kept until Save.
package main

import (
	"io"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// termColumnWidth is the width of the Term column; "heard as" gets the rest.
const termColumnWidth = 220

// termRow is one line of the list.
type termRow struct {
	term, heard *widget.Entry
	box         fyne.CanvasObject
}

// termsEditor is the list and its buttons. Fyne thread only.
type termsEditor struct {
	rows     []*termRow
	list     *fyne.Container
	count    *widget.Label
	win      fyne.Window
	relayout func() // the list's height changed
}

func newTermsEditor(terms []Term, win fyne.Window, relayout func()) *termsEditor {
	t := &termsEditor{list: container.NewVBox(), count: widget.NewLabel(""), win: win, relayout: relayout}
	for _, term := range terms {
		t.add(term)
	}
	t.showCount()
	return t
}

// content is the whole tab.
func (t *termsEditor) content() fyne.CanvasObject {
	addBtn := widget.NewButtonWithIcon("Add term", theme.ContentAddIcon(), func() {
		r := t.add(Term{})
		t.changed()
		t.win.Canvas().Focus(r.term)
	})
	removeAll := widget.NewButton("Remove all…", func() {
		dialog.ShowConfirm("Remove all terms", "Remove every term from the list?", func(ok bool) {
			if ok {
				t.set(nil)
			}
		}, t.win)
	})
	// The headings sit over their columns: the same widths as a row.
	head := func(s string) *widget.Label {
		return widget.NewLabelWithStyle(s, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	}
	headings := container.NewBorder(nil, nil, t.termCell(head("Term")), nil,
		head("Often comes out as (separate with commas)"))
	return container.NewVBox(
		hint("(Names and terms LucidType should get right. A \"comes out as\" spelling is replaced with the term in every dictation mode, and Cleanup and Rewrite are told how each term is spelled. Changes apply when you press Save.)"),
		container.NewHBox(addBtn, widget.NewButton("Import CSV…", t.importCSV), removeAll, t.count),
		hint("(A CSV file for import has the term in the first column and the wrong spellings in the next ones. Importing replaces the list.)"),
		widget.NewSeparator(),
		headings,
		t.list,
	)
}

// termCell gives o the width of the Term column.
func (t *termsEditor) termCell(o fyne.CanvasObject) fyne.CanvasObject {
	return container.NewGridWrap(fyne.NewSize(termColumnWidth, o.MinSize().Height), o)
}

// add appends one row.
func (t *termsEditor) add(term Term) *termRow {
	r := &termRow{term: newEntry(term.Term), heard: newEntry(strings.Join(term.HeardAs, ", "))}
	remove := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() {
		for i, x := range t.rows {
			if x == r {
				t.rows = append(t.rows[:i], t.rows[i+1:]...)
				break
			}
		}
		t.list.Remove(r.box)
		t.changed()
	})
	r.box = container.NewBorder(nil, nil, t.termCell(r.term), remove, r.heard)
	t.rows = append(t.rows, r)
	t.list.Add(r.box)
	return r
}

// set replaces the whole list.
func (t *termsEditor) set(terms []Term) {
	t.rows = nil
	t.list.RemoveAll()
	for _, term := range terms {
		t.add(term)
	}
	t.changed()
}

func (t *termsEditor) showCount() {
	if len(t.rows) == 1 {
		t.count.SetText("1 term")
		return
	}
	t.count.SetText(strconv.Itoa(len(t.rows)) + " terms")
}

func (t *termsEditor) changed() {
	t.showCount()
	t.relayout()
}

// terms is the list as typed: rows without a term are left out.
func (t *termsEditor) terms() []Term {
	var out []Term
	for _, r := range t.rows {
		if term := strings.TrimSpace(r.term.Text); term != "" {
			out = append(out, Term{Term: term, HeardAs: splitHeardAs(r.heard.Text)})
		}
	}
	return out
}

// splitHeardAs splits the "comes out as" box at its commas.
func splitHeardAs(s string) []string {
	var out []string
	for _, h := range strings.Split(s, ",") {
		if h = strings.TrimSpace(h); h != "" {
			out = append(out, h)
		}
	}
	return out
}

// importCSV asks for a file and puts its terms in the list.
func (t *termsEditor) importCSV() {
	d := dialog.NewFileOpen(func(f fyne.URIReadCloser, err error) {
		if err == nil && f == nil {
			return // cancelled
		}
		var list []Term
		if err == nil {
			defer f.Close()
			var data []byte
			if data, err = io.ReadAll(io.LimitReader(f, 1<<20)); err == nil {
				list, err = parseTermsCSV(data)
			}
		}
		if err != nil {
			dialog.ShowError(err, t.win)
			return
		}
		t.set(list)
	}, t.win)
	d.SetFilter(storage.NewExtensionFileFilter([]string{".csv"}))
	d.Show()
}
