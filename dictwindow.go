// dictwindow.go: the "Dictate in LucidType" capture window.
//
// When Settings → Dictation → "Dictate in LucidType" is on, pressing the
// dictation hotkey opens THIS window and starts a continuous listening
// session (not push-to-talk): transcripts stream in as you speak, the box is
// editable, and the session ends when you click "Done Dictating", close the
// window, or press the hotkey again. On finish, the flow in main.go hands the
// captured text to the review window (review.go) to clean up before output.
//
// Why a continuous session + a cleanup pass: it sidesteps the silence-duration
// problem entirely. It no longer matters where the VAD cuts a chunk — every
// fragment flows into one buffer, and the review/cleanup step re-punctuates the
// whole thing into proper sentences.
//
// Threading mirrors settings.go/review.go: a walk window must be created and
// pumped on one OS-locked thread, so the window runs on its own goroutine with
// runtime.LockOSThread. The transcription consumer (a different goroutine)
// feeds text in via mw.Synchronize; the flow reads/closes the window the same
// way.
package main

import (
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

// dictSession is one capture window plus the channels the flow uses to learn
// when the user is finished and to tear the window down.
type dictSession struct {
	mw   *walk.MainWindow
	edit *walk.TextEdit

	doneCh    chan struct{} // closed when the user asks to finish (button / X)
	doneOnce  sync.Once
	closed    chan struct{} // closed after the window's message loop exits
	finishing bool          // GUI-thread flag: the flow is closing us on purpose
}

// Done fires when the user clicks "Done Dictating" or closes the window. (A
// hotkey toggle also finishes the session, but that path is handled by the
// flow watching the hotkey directly — see runContinuousDictation.)
func (s *dictSession) Done() <-chan struct{} { return s.doneCh }

func (s *dictSession) signalDone() {
	s.doneOnce.Do(func() { close(s.doneCh) })
}

// openDictSession creates the capture window on its own OS-locked thread and
// returns once it is built (or an error if creation failed).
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

func openDictSession() (*dictSession, error) {
	s := &dictSession{
		doneCh: make(chan struct{}),
		closed: make(chan struct{}),
	}
	ready := make(chan error, 1)
	go s.run(ready)
	if err := <-ready; err != nil {
		return nil, err
	}
	return s, nil
}

func (s *dictSession) run(ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	err := (MainWindow{
		AssignTo: &s.mw,
		Title:    "LucidType — Dictation",
		MinSize:  Size{Width: 480, Height: 360},
		Visible:  true, // Create() only Show()s the window when this is true
		Layout:   VBox{},
		Children: []Widget{
			Label{Text: "Listening… speak naturally. Click \"Done Dictating\" when finished — your text goes to the review window to clean up."},
			TextEdit{AssignTo: &s.edit, VScroll: true, MinSize: Size{Height: 240},
				Text: toCRLF(dictStartText(currentConfig().DictateStartMode))},
			Composite{
				Layout: HBox{},
				Children: []Widget{
					// "Done Dictating" sits bottom-LEFT, per the requested layout.
					PushButton{Text: "Done Dictating", OnClicked: s.signalDone},
					HSpacer{},
					PushButton{Text: "Clear Text", OnClicked: func() { _ = s.edit.SetText("") }},
				},
			},
		},
	}).Create()
	if err != nil {
		ready <- err
		return
	}

	// Closing via the X = "finish", but don't let it close yet — the flow
	// needs to read the captured text first. Cancel the close and signal done;
	// the flow then calls close(), which sets finishing=true so this guard
	// lets the programmatic close through.
	s.mw.Closing().Attach(func(canceled *bool, reason walk.CloseReason) {
		if s.finishing {
			return
		}
		*canceled = true
		s.signalDone()
	})

	// Pop in front of the source app once, on open (a global hotkey leaves the
	// source app foreground, so we're a background process — same z-order +
	// AttachThreadInput dance the review window uses; delayed so the message
	// loop is pumping first).
	go func() {
		time.Sleep(60 * time.Millisecond)
		s.mw.Synchronize(func() {
			hwnd := uintptr(s.mw.Handle())
			bringToFront(hwnd)
			forceForeground(hwnd)
		})
	}()

	ready <- nil
	s.mw.Run() // blocks pumping messages until the window closes
	close(s.closed)
}

// append adds one transcript fragment on the GUI thread (flowing prose +
// auto-scroll to the tail). Safe to call from any goroutine.
func (s *dictSession) append(text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	s.mw.Synchronize(func() {
		sep := ""
		if existing := s.edit.Text(); existing != "" &&
			!strings.HasSuffix(existing, " ") && !strings.HasSuffix(existing, "\n") {
			sep = " "
		}
		// toCRLF so any stray newline renders as a real line break in the EDIT
		// control (a lone \n collapses — see review.go).
		s.edit.AppendText(toCRLF(sep + text))
		// AppendText restores the prior selection, so park the caret at the end
		// and scroll there so live text stays visible.
		n := s.edit.TextLength()
		s.edit.SetTextSelection(n, n)
		s.edit.ScrollToCaret()
	})
}

// text returns the current (possibly hand-edited) contents, read on the GUI
// thread.
func (s *dictSession) text() string {
	ch := make(chan string, 1)
	s.mw.Synchronize(func() { ch <- s.edit.Text() })
	return <-ch
}

// close tears the window down (from the flow) and waits for its message loop
// to exit. finishing=true makes the Closing guard allow the close.
func (s *dictSession) close() {
	s.mw.Synchronize(func() {
		s.finishing = true
		_ = s.mw.Close()
	})
	<-s.closed
}
