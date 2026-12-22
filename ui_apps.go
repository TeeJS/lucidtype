// ui_apps.go: the Apps tab of Settings: what else to tell the AI about text
// going into a particular app. Like the rest of Settings, nothing is kept
// until Save.
package main

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

type appRow struct {
	app, instructions *widget.Entry
	box               fyne.CanvasObject
}

// appsEditor is the list and its button. Fyne thread only.
type appsEditor struct {
	rows     []*appRow
	list     *fyne.Container
	win      fyne.Window
	relayout func() // the list's height changed
}

func newAppsEditor(rules []AppRule, win fyne.Window, relayout func()) *appsEditor {
	a := &appsEditor{list: container.NewVBox(), win: win, relayout: relayout}
	for _, r := range rules {
		a.add(r)
	}
	return a
}

// content is the whole tab.
func (a *appsEditor) content() fyne.CanvasObject {
	addBtn := widget.NewButtonWithIcon("Add app", theme.ContentAddIcon(), func() {
		r := a.add(AppRule{})
		a.relayout()
		a.win.Canvas().Focus(r.app)
	})
	head := func(s string) *widget.Label {
		return widget.NewLabelWithStyle(s, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	}
	headings := container.NewBorder(nil, nil, a.appCell(head("Window title has")), nil,
		head("Also tell the AI"))
	return container.NewVBox(
		hint("(Extra instructions for Cleanup, Rewrite and Hands-free – polished, by app.)"),
		hint("(For example: Teams — keep it casual. Gmail — start with a greeting.)"),
		container.NewHBox(addBtn),
		widget.NewSeparator(),
		headings,
		a.list,
	)
}

func (a *appsEditor) appCell(o fyne.CanvasObject) fyne.CanvasObject {
	return container.NewGridWrap(fyne.NewSize(termColumnWidth, o.MinSize().Height), o)
}

func (a *appsEditor) add(rule AppRule) *appRow {
	r := &appRow{app: newEntry(rule.App), instructions: newEntry(rule.Instructions)}
	remove := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() {
		for i, x := range a.rows {
			if x == r {
				a.rows = append(a.rows[:i], a.rows[i+1:]...)
				break
			}
		}
		a.list.Remove(r.box)
		a.relayout()
	})
	r.box = container.NewBorder(nil, nil, a.appCell(r.app), remove, r.instructions)
	a.rows = append(a.rows, r)
	a.list.Add(r.box)
	return r
}

// rules is the list as typed: empty rows are left out.
func (a *appsEditor) rules() []AppRule {
	var out []AppRule
	for _, r := range a.rows {
		app, ins := strings.TrimSpace(r.app.Text), strings.TrimSpace(r.instructions.Text)
		if app != "" || ins != "" {
			out = append(out, AppRule{App: app, Instructions: ins})
		}
	}
	return out
}
