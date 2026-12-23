// ui_history.go: the History window (tray → History…): the last 7 days of
// dictations and cleanups, newest first. Pick one to copy it, or to clean it up again in
// the review window.
package main

import (
	"log"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// historyWin is the open History window, or nil. Fyne thread only.
var historyWin fyne.Window

// openHistory shows the History window, with the list as of now. Fyne thread
// (tray menu and Settings button).
func openHistory() {
	if historyWin != nil {
		historyWin.Close() // rebuild, so it shows what was dictated since
	}
	w := fyneApp.NewWindow("LucidType — History")
	historyWin = w

	entries := loadHistory()
	// newest first
	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}

	heard := widget.NewMultiLineEntry()
	heard.Wrapping = fyne.TextWrapWord
	final := widget.NewMultiLineEntry()
	final.Wrapping = fyne.TextWrapWord

	all, selected := entries, -1
	copyBtn := widget.NewButton("Copy", func() { go copyForUser(entries[selected].Text()) })
	copyBtn.Importance = widget.HighImportance
	copyHeardBtn := widget.NewButton("Copy original", func() { go copyForUser(entries[selected].Heard) })
	redoBtn := widget.NewButton("Clean up again…", func() { go redoFromHistory(entries[selected].Heard) })
	for _, b := range []*widget.Button{copyBtn, copyHeardBtn, redoBtn} {
		b.Disable()
	}

	list := widget.NewList(
		func() int { return len(entries) },
		func() fyne.CanvasObject {
			l := widget.NewLabel("")
			l.Truncation = fyne.TextTruncateEllipsis
			return l
		},
		func(i widget.ListItemID, o fyne.CanvasObject) {
			e := entries[i]
			o.(*widget.Label).SetText(e.Time.Format("Mon 3:04 PM") + "  " + strings.Join(strings.Fields(e.Text()), " "))
		},
	)
	list.OnSelected = func(i widget.ListItemID) {
		selected = i
		heard.SetText(toLF(entries[i].Heard))
		final.SetText(toLF(entries[i].Final))
		copyBtn.Enable()
		copyHeardBtn.Enable()
		redoBtn.Enable()
	}

	// Typing in the search box narrows the list to entries holding that text.
	search := widget.NewEntry()
	search.SetPlaceHolder("Search")
	search.OnChanged = func(q string) {
		entries = searchHistory(all, q)
		selected = -1
		list.UnselectAll()
		heard.SetText("")
		final.SetText("")
		copyBtn.Disable()
		copyHeardBtn.Disable()
		redoBtn.Disable()
		list.Refresh()
		if len(entries) > 0 {
			list.Select(0)
		}
	}

	clearBtn := widget.NewButton("Clear history…", func() {
		dialog.ShowConfirm("Clear history", "Delete the whole history? This can't be undone.", func(ok bool) {
			if !ok {
				return
			}
			if err := clearHistory(); err != nil {
				dialog.ShowError(err, w)
				return
			}
			log.Print("history: cleared")
			openHistory()
		}, w)
	})

	details := container.NewGridWithRows(2,
		container.NewBorder(widget.NewLabel("Original:"), nil, nil, nil, heard),
		container.NewBorder(widget.NewLabel("After Cleanup or a Style:"), nil, nil, nil, final),
	)
	buttons := container.NewBorder(nil, nil, clearBtn, container.NewHBox(copyHeardBtn, redoBtn, copyBtn))

	var top fyne.CanvasObject
	if currentConfig().HistoryOff {
		top = container.NewHBox(widget.NewLabel("The history is turned off; nothing new is saved."),
			widget.NewButton("Turn it on in Settings", func() { failureOpenTabFn("History") }))
	}
	split := container.NewHSplit(container.NewBorder(search, nil, nil, nil, list), details)
	split.Offset = 0.45
	w.SetContent(container.NewBorder(top, buttons, nil, nil, split))
	w.SetOnClosed(func() {
		if historyWin == w {
			historyWin = nil
		}
	})
	w.Resize(fyne.NewSize(820, 520))
	w.CenterOnScreen()
	w.Show()
	raiseWindow(w)
	if len(entries) > 0 {
		list.Select(0)
	}
}

// redoFromHistory runs a past dictation through the review window. The window
// it was first typed into is not known any more, so Apply copies the result.
// Not on Fyne's thread (the review window is waited for).
func redoFromHistory(text string) {
	if !replaceBusy.CompareAndSwap(false, true) {
		showTrayNotice("LucidType", "Another cleanup is still open. Finish it first.", false)
		return
	}
	defer replaceBusy.Store(false)
	applied, edited := showReviewWindow(text, "cleanup", transformText, captureSourceApp())
	edited = strings.TrimSpace(edited)
	if !applied || edited == "" {
		return
	}
	recordDictation(text, edited)
	copyForUser(edited)
}
