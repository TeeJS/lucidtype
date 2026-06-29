// dictwindow.go: the "Dictate in LucidType" scratchpad window.
//
// When the Settings → Dictation option "Dictate in LucidType" is on, the
// streaming dictation consumer (main.go) routes each transcript fragment to
// THIS window instead of pasting it into the active app. The window is a
// persistent scratchpad: it opens on the first fragment, stays open across
// multiple hotkey presses (text accumulates), and is editable so you can fix
// things by hand. Closing it (X) just closes it — the next dictation reopens
// a fresh one.
//
// Phase 1 (this file) = capture + display + Copy/Clear. Phase 2 will add
// "auto-clean as it goes" (run completed sentences through the cleaner). The
// end goal is why the text lives in our own window rather than the target app:
// cleaning means rewriting text in place, which is safe to do here and fragile
// to do in someone else's app.
//
// Threading mirrors settings.go/review.go: walk windows must be created and
// pumped on one OS-locked thread, so the window runs on its own goroutine with
// runtime.LockOSThread. The dictation consumer runs on a different goroutine
// and feeds text in via mw.Synchronize (the same cross-thread hand-off the
// settings mic meter uses).
package main

import (
	"log"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

// dictWindow owns the walk window and its text box.
type dictWindow struct {
	mw   *walk.MainWindow
	edit *walk.TextEdit
}

// dictMu guards dictCurrent. dictCurrent is non-nil exactly while a window is
// open; the window goroutine clears it on close. The dictation consumer is
// serial (one chunk at a time), so showDictationText is never called
// concurrently — the mutex is defense-in-depth against that assumption
// changing, plus it orders the open/close hand-off cleanly.
var (
	dictMu      sync.Mutex
	dictCurrent *dictWindow
)

// showDictationText appends one transcript fragment to the dictation window,
// opening the window first if it isn't already up. Safe to call from any
// goroutine. A no-op if the window can't be created (logged once there).
func showDictationText(text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	w := ensureDictWindow()
	if w != nil {
		w.append(text)
	}
}

// ensureDictWindow returns the live window, creating it (on its own thread)
// and blocking until it's built if none is open. Returns nil if creation
// failed.
func ensureDictWindow() *dictWindow {
	dictMu.Lock()
	defer dictMu.Unlock()
	if dictCurrent != nil {
		return dictCurrent
	}
	// Spawn the window on a dedicated OS-locked thread and wait until it has
	// been built (or failed). Holding dictMu across the wait is safe:
	// runDictWindow never touches dictMu before sending on ready.
	ready := make(chan *dictWindow, 1)
	go runDictWindow(ready)
	dictCurrent = <-ready
	return dictCurrent
}

// runDictWindow builds the window, signals readiness, then pumps its message
// loop until the user closes it. On close it clears dictCurrent so the next
// dictation opens a fresh window.
func runDictWindow(ready chan<- *dictWindow) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	w := &dictWindow{}
	err := (MainWindow{
		AssignTo: &w.mw,
		Title:    "LucidType — Dictation",
		MinSize:  Size{Width: 480, Height: 360},
		Visible:  true, // Create() only Show()s the window when this is true
		Layout:   VBox{},
		Children: []Widget{
			Label{Text: "Dictation appears here. Edit freely; auto-clean is coming soon."},
			TextEdit{AssignTo: &w.edit, VScroll: true, MinSize: Size{Height: 240}},
			Composite{
				Layout: HBox{},
				Children: []Widget{
					HSpacer{},
					PushButton{Text: "Copy", OnClicked: w.copyAll},
					PushButton{Text: "Clear", OnClicked: w.clearAll},
				},
			},
		},
	}).Create()
	if err != nil {
		log.Printf("dictation window: create failed: %v", err)
		ready <- nil
		return
	}

	// Pop in front of the source app once, on open. A global hotkey leaves the
	// source app foreground, so like the review window we force our window up
	// via the z-order toggle + AttachThreadInput dance (SetForegroundWindow is
	// blocked for a background process). Delay so the message loop is pumping
	// before we touch z-order, same as review.go. We do this only at open —
	// not on every fragment — so it doesn't yank focus while you work.
	go func() {
		time.Sleep(60 * time.Millisecond)
		w.mw.Synchronize(func() {
			hwnd := uintptr(w.mw.Handle())
			bringToFront(hwnd)
			forceForeground(hwnd)
		})
	}()

	ready <- w
	w.mw.Run() // blocks pumping messages until the window is closed

	dictMu.Lock()
	if dictCurrent == w {
		dictCurrent = nil
	}
	dictMu.Unlock()
	log.Print("dictation window: closed")
}

// append adds one fragment to the text box on the GUI thread, inserting a
// separating space so fragments read as flowing prose, then scrolls to the
// end so the latest words stay visible.
func (w *dictWindow) append(text string) {
	w.mw.Synchronize(func() {
		sep := ""
		if existing := w.edit.Text(); existing != "" &&
			!strings.HasSuffix(existing, " ") && !strings.HasSuffix(existing, "\n") {
			sep = " "
		}
		// toCRLF so any stray newline in a transcript renders as a real line
		// break in the EDIT control (lone \n collapses — see review.go).
		w.edit.AppendText(toCRLF(sep + text))
		// AppendText restores the prior selection, so it doesn't scroll. Park
		// the caret at the end and scroll there so live text follows along.
		n := w.edit.TextLength()
		w.edit.SetTextSelection(n, n)
		w.edit.ScrollToCaret()
	})
}

// copyAll puts the whole transcript on the clipboard.
func (w *dictWindow) copyAll() {
	if err := writeClipboardText(w.edit.Text()); err != nil {
		log.Printf("dictation window: copy failed: %v", err)
	}
}

// clearAll empties the scratchpad.
func (w *dictWindow) clearAll() {
	_ = w.edit.SetText("")
}
