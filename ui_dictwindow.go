// ui_dictwindow.go: the LucidType dictation window, built with Fyne.
//
// When Settings → Dictation → Dictation mode is "LucidType window", pressing the
// dictation hotkey opens THIS window and starts a continuous listening
// session (not push-to-talk): transcripts stream in as you speak, the box is
// editable, and the session ends when you click "Done Dictating", close the
// window, or press the hotkey again. On finish, the flow in main.go hands the
// captured text to the review window (ui_review.go) to clean up before output.
//
// Why a continuous session + a cleanup pass: it sidesteps the silence-duration
// problem entirely. It no longer matters where the VAD cuts a chunk — every
// fragment flows into one buffer, and the review/cleanup step re-punctuates the
// whole thing into proper sentences.
//
// Threading: Fyne owns one UI thread. The transcription consumer (another
// goroutine) feeds text in with append, which hands the work to that thread
// with fyne.Do; the flow reads the text and closes the window with
// fyne.DoAndWait, which waits for the UI thread to finish the job. Never call
// text() or close() FROM the UI thread — DoAndWait would wait on itself.
package main

import (
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// dictSession is one capture window plus the channels the flow uses to learn
// when the user is finished and to know the window is gone.
type dictSession struct {
	win  fyne.Window
	edit *widget.Entry

	doneCh    chan struct{} // closed when the user asks to finish (button / X)
	doneOnce  sync.Once
	closed    chan struct{} // closed once the window has actually closed
	finishing bool          // UI-thread flag: the flow is closing us on purpose
}

// Done fires when the user clicks "Done Dictating" or closes the window. (A
// hotkey toggle also finishes the session, but that path is handled by the
// flow watching the hotkey directly — see runContinuousDictation.)
func (s *dictSession) Done() <-chan struct{} { return s.doneCh }

func (s *dictSession) signalDone() {
	s.doneOnce.Do(func() { close(s.doneCh) })
}

// lastDictation is the text the previous dictation window held when it
// finished, kept in memory for DictateStartMode "append".
var (
	lastDictMu    sync.Mutex
	lastDictation string
)

func rememberDictation(text string) {
	lastDictMu.Lock()
	lastDictation = text
	lastDictMu.Unlock()
}

// dictStartText is what a new dictation window starts with.
func dictStartText(mode string) string {
	if mode != "append" {
		return ""
	}
	lastDictMu.Lock()
	defer lastDictMu.Unlock()
	return lastDictation
}

// openDictSession builds and shows the capture window on Fyne's thread and
// returns once it is up. (It can't fail the way the old walk window could;
// the error return keeps main.go's call site unchanged.)
func openDictSession() (*dictSession, error) {
	s := &dictSession{
		doneCh: make(chan struct{}),
		closed: make(chan struct{}),
	}
	fyne.DoAndWait(s.build)
	return s, nil
}

// build creates the window. Runs on the UI thread.
func (s *dictSession) build() {
	w := fyneApp.NewWindow("LucidType — Dictation")
	s.win = w

	s.edit = widget.NewMultiLineEntry()
	s.edit.Wrapping = fyne.TextWrapWord
	s.edit.SetText(toLF(dictStartText(currentConfig().DictateStartMode)))

	intro := widget.NewLabel("Listening… speak naturally. Click \"Done Dictating\" when finished — your text goes to the review window to clean up.")
	intro.Wrapping = fyne.TextWrapWord

	// "Done Dictating" sits bottom-LEFT, "Clear Text" bottom-RIGHT.
	done := widget.NewButton("Done Dictating", s.signalDone)
	done.Importance = widget.HighImportance
	clear := widget.NewButton("Clear Text", func() { s.edit.SetText("") })
	buttons := container.NewBorder(nil, nil, done, clear)

	w.SetContent(container.NewBorder(intro, buttons, nil, nil, s.edit))
	w.Resize(fyne.NewSize(560, 420))
	w.CenterOnScreen()

	// Closing via the X = "finish", but don't close yet — the flow needs to
	// read the captured text first. The flow then calls close(), which sets
	// finishing=true so the programmatic close goes through.
	w.SetCloseIntercept(func() {
		if s.finishing {
			w.Close()
			return
		}
		s.signalDone()
	})
	w.SetOnClosed(func() { close(s.closed) })

	w.Show()
	// A global hotkey leaves the source app in front, so we're a background
	// process: pop the window to the front and give it the keyboard.
	raiseWindow(w)
	w.Canvas().Focus(s.edit)
}

// append adds one transcript fragment (flowing prose) and keeps the end of
// the text in view. Safe to call from any goroutine.
func (s *dictSession) append(text string) {
	if text == "" {
		return
	}
	fyne.Do(func() {
		existing := s.edit.Text
		sep := ""
		if existing != "" && !strings.HasSuffix(existing, " ") && !strings.HasSuffix(existing, "\n") &&
			!strings.HasPrefix(text, "\n") && !strings.HasPrefix(text, ",") {
			sep = " "
		}
		s.edit.SetText(existing + sep + toLF(text))
		// Park the caret at the very end so the user's next typing lands
		// after the new words…
		lines := strings.Split(s.edit.Text, "\n")
		s.edit.CursorRow = len(lines) - 1
		s.edit.CursorColumn = len([]rune(lines[len(lines)-1]))
		s.edit.Refresh()
		// …and scroll there so live text stays visible.
		if sc := entryScroller(s.edit); sc != nil {
			sc.ScrollToBottom()
		}
	})
}

// text returns the current (possibly hand-edited) contents.
func (s *dictSession) text() string {
	var t string
	fyne.DoAndWait(func() { t = s.edit.Text })
	return t
}

// close tears the window down (from the flow) and waits until it is gone.
func (s *dictSession) close() {
	fyne.DoAndWait(func() {
		s.finishing = true
		s.win.Close()
	})
	<-s.closed
}
