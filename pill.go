// pill.go: the hands-free dictation modes (Settings → Dictation → Hands-free –
// raw / Hands-free – polished). Press the dictation hotkey: a small pill appears at the bottom
// of the screen and listens. Press the hotkey again: what you said is pasted
// once, at the cursor, as Raw (exactly what you said), Cleanup or Style.
// Esc or the pill's X cancels and throws the recording away.
//
// The pill must NEVER take keyboard focus, or the paste would land in the
// pill instead of the app you're typing in. Two pieces make that true:
//   - GLFW (Fyne's window layer) focuses a window when it's shown, unless the
//     FocusOnShow hint is off; showPillWindow turns it off around Show.
//   - makePillNonActivating (pill_windows.go / pill_darwin.go) tells the OS
//     that clicking the pill must not activate it.
//
// Transcription runs in the background while you talk (one chunk at a time,
// in order, the same as live mode), so stopping only waits for the last chunk
// and the AI step.
package main

import (
	"image/color"
	"log"
	"math"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/go-gl/glfw/v3.4/glfw"
)

func pillStyleLabel(key string) string {
	for _, s := range rewriteStyles {
		if s.Key == key {
			return s.Label
		}
	}
	return "Professional"
}

// pillMaxMessage caps a message on the pill (an AI server's error can be
// a page of JSON). The full text is always in the log.
const pillMaxMessage = 90

func shortMessage(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > pillMaxMessage {
		return string(r[:pillMaxMessage-1]) + "…"
	}
	return s
}

// pillSession is one helper-pill recording: its window, the finish chosen on
// it, and the channel the X button / Esc closes to cancel.
type pillSession struct {
	win fyne.Window

	polished bool // Hands-free – polished: a Cleanup/Style click is remembered

	mu     sync.Mutex
	finish string // pillFinishRaw / pillFinishCleanup / pillFinishStyle
	style  string // the rewrite style, when finish is pillFinishStyle

	cancelOnce sync.Once
	cancelCh   chan struct{}

	// Widgets, touched only on the Fyne thread.
	levelBar  *canvas.Rectangle
	levelBox  *fyne.Container
	rawBtn    *widget.Button
	cleanBtn  *widget.Button
	styleBtn  *widget.Button
	row       *fyne.Container
	status    *widget.Label
	msgClose  *widget.Button // the X beside a message, when the row is hidden
	msgBox    *fyne.Container
	menu      *fyne.Container
	body      *fyne.Container
	lastLevel time.Time
	closed    bool // set when the window closes; Fyne thread only
}

// pillSavedPos is where the user last dragged the pill (fractions, see
// PillPos), or nil for the default bottom centre. The platform placePill
// reads it. Touched only on the Fyne thread.
var pillSavedPos *PillPos

// pillOpen is the recording bar on screen right now, or nil. Fyne thread.
var pillOpen *pillSession

// resetPillPosition is the tray menu's "Reset recording bar position"
// (T.J. #718): it forgets the dragged spot, moves a bar that's open right
// now to the bottom centre at once, and otherwise says where the next one
// will open, so the click always visibly does something (T.J. #791).
// Fyne thread (a menu callback).
func resetPillPosition() {
	log.Printf("recording bar: position reset to the bottom centre")
	pillSavedPos = nil
	go savePillPos(nil)
	if s := pillOpen; s != nil && !s.closed {
		s.fit() // re-places it, now at the default spot
		return
	}
	showTrayNotice("LucidType", "The recording bar will open at the bottom centre of the screen.", false)
}

// pillGrip is the ⋮ handle at the pill's left end: drag it to move the pill
// (T.J., #659). Dragging moves the window directly and never activates it,
// so the app being typed into keeps keyboard focus. When the drag ends, the
// spot is saved and the pill opens there next time.
//
// It doesn't use Fyne's drag events. On the Mac they never arrive (a window
// that can't become key doesn't pass drags on to GLFW), and on Windows they
// can't be trusted while the window moves under the pointer. So both
// platforms do the same thing: from the press, follow the mouse every
// ~16 ms until the button comes up (pillFollowMouse).
type pillGrip struct {
	widget.BaseWidget
	s *pillSession
}

func newPillGrip(s *pillSession) *pillGrip {
	g := &pillGrip{s: s}
	g.ExtendBaseWidget(g)
	return g
}

func (g *pillGrip) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(widget.NewIcon(theme.MoreVerticalIcon()))
}

// MouseDown starts following the mouse from the exact press point.
func (g *pillGrip) MouseDown(*desktop.MouseEvent) { pillFollowMouse(g.s) }

func (g *pillGrip) MouseUp(*desktop.MouseEvent) {}

// pillFollowing is true while a grip drag is being followed (Fyne thread).
var pillFollowing bool

// pillFollowMouse moves the pill with the mouse until the button is let go:
// every ~16 ms, the window goes to its start spot plus how far the cursor
// has moved on screen (pillDragMove). On release, the spot is saved
// (pillDragEnded). A pill closed mid-drag just stops. Fyne thread.
func pillFollowMouse(s *pillSession) {
	if pillFollowing {
		return
	}
	pillFollowing = true
	pillDragStart(s.win)
	go func() {
		t := time.NewTicker(16 * time.Millisecond)
		defer t.Stop()
		for range t.C {
			done := false
			fyne.DoAndWait(func() {
				if s.closed {
					pillFollowing, done = false, true
					return
				}
				if pillPrimaryButtonDown() {
					pillDragMove(s.win)
					return
				}
				pillFollowing, done = false, true
				pillDragEnded(s.win)
			})
			if done {
				return
			}
		}
	}()
}

// pillDragEnded remembers where a drag left the pill (so growing it for the
// Style menu doesn't snap it back) and saves it for the next pill. Fyne
// thread.
func pillDragEnded(w fyne.Window) {
	fx, fy, ok := pillPositionFraction(w)
	if !ok {
		return
	}
	p := PillPos{X: fx, Y: fy}
	pillSavedPos = &p
	go savePillPos(&p)
}

// savePillPos stores the pill's spot in config.json. It changes only that
// one field, starting from the live config, so nothing else moves.
func savePillPos(p *PillPos) {
	configWriteMu.Lock()
	defer configWriteMu.Unlock()
	next := currentConfig()
	next.PillPos = p
	if err := next.Save(); err != nil {
		log.Printf("recording bar: saving position: %v", err)
	}
	appConfig.Store(&next)
}

// pillBorderColor is the pill's outline colour: the theme's accent blue, the
// same as the selected button, so it stands out over dark windows (T.J.,
// #648). Both platform halves draw their outline in this one colour.
func pillBorderColor() color.Color { return theme.Color(theme.ColorNamePrimary) }

// openPill builds and shows the pill for one recording, starting on the
// mode's choice: Raw for Hands-free – raw; Cleanup or the
// Style from Settings for Hands-free – polished. Safe from any goroutine.
func openPill(cfg Config) *pillSession {
	s := &pillSession{
		finish:   pillFinishRaw,
		style:    cfg.PillStyle,
		cancelCh: make(chan struct{}),
	}
	if cfg.DictationMode == dictationModePillPolished {
		s.polished = true
		s.finish = cfg.PillFinish
		if !validPillFinish(s.finish) {
			s.finish = pillFinishCleanup
		}
	}
	if !validRewriteStyle(s.style) {
		s.style = "professional"
	}
	// Custom needs a custom prompt; without one, Style falls back to
	// Professional so the pill never offers something that can't work.
	customSet := strings.TrimSpace(cfg.RewritePromptCustom) != ""
	if s.style == "custom" && !customSet {
		s.style = "professional"
	}

	ready := make(chan struct{})
	fyne.Do(func() {
		pillSavedPos = nil
		if cfg.PillPos != nil {
			p := PillPos{X: clampUnit(cfg.PillPos.X), Y: clampUnit(cfg.PillPos.Y)}
			pillSavedPos = &p
		}
		s.build(customSet)
		showPillWindow(s.win)
		s.fit()
		pillOpen = s
		close(ready)
	})
	<-ready
	return s
}

func (s *pillSession) build(customSet bool) {
	drv, ok := fyneApp.Driver().(desktop.Driver)
	if !ok {
		log.Print("recording bar: this platform can't make a borderless window")
		s.win = fyneApp.NewWindow("LucidType")
	} else {
		s.win = drv.CreateSplashWindow() // borderless, no title bar
	}

	mic := widget.NewIcon(theme.MediaRecordIcon())

	// Level bar: a filled bar inside a fixed track, redrawn from the
	// recording's own loudness (setLevel).
	track := canvas.NewRectangle(theme.Color(theme.ColorNameInputBorder))
	track.CornerRadius = 3
	s.levelBar = canvas.NewRectangle(theme.Color(theme.ColorNamePrimary))
	s.levelBar.CornerRadius = 3
	s.levelBox = container.NewWithoutLayout(track, s.levelBar)
	track.Resize(fyne.NewSize(40, 8))
	track.Move(fyne.NewPos(0, 0))
	s.levelBar.Resize(fyne.NewSize(0, 8))
	levelSlot := container.NewCenter(container.NewGridWrap(fyne.NewSize(40, 8), s.levelBox))

	s.rawBtn = widget.NewButton("Raw", func() { s.choose(pillFinishRaw, "") })
	s.cleanBtn = widget.NewButton("Cleanup", func() { s.choose(pillFinishCleanup, "") })
	s.styleBtn = widget.NewButton("", s.toggleMenu)
	closeBtn := widget.NewButtonWithIcon("", theme.CancelIcon(), s.cancel)
	closeBtn.Importance = widget.LowImportance

	s.status = widget.NewLabel("")
	s.status.Wrapping = fyne.TextWrapWord
	// The message line: its own X, shown while the row (and its X) is
	// hidden, so the pill can be cancelled at any time — even "Working…".
	s.msgClose = widget.NewButtonWithIcon("", theme.CancelIcon(), s.cancel)
	s.msgClose.Importance = widget.LowImportance
	s.msgClose.Hide()
	s.msgBox = container.NewBorder(nil, nil, nil, s.msgClose, s.status)
	s.msgBox.Hide()

	grip := newPillGrip(s)
	s.row = container.NewHBox(grip, mic, levelSlot, s.rawBtn, s.cleanBtn, s.styleBtn, layout.NewSpacer(), closeBtn)

	// The Style menu opens ABOVE the row by growing the pill upward (a Fyne
	// pop-up can't leave a 44-unit-tall window).
	var items []fyne.CanvasObject
	for _, st := range rewriteStyles {
		st := st
		b := widget.NewButton(st.Label, func() { s.choose(pillFinishStyle, st.Key); s.toggleMenu() })
		b.Alignment = widget.ButtonAlignLeading
		b.Importance = widget.LowImportance
		if st.Key == "custom" && !customSet {
			b.SetText(customNoPromptLabel)
			b.Disable()
		}
		items = append(items, b)
	}
	s.menu = container.NewVBox(items...)
	s.menu.Hide()

	bg := canvas.NewRectangle(theme.Color(theme.ColorNameOverlayBackground))
	// Square: the window itself is rounded (8 px on Windows 11, 8 pt on the
	// Mac, see makePillNonActivating), so a rounded background here would
	// leave its corners showing the window behind it.
	// No stroke here: the window draws its own accent-coloured outline along
	// its rounded edge (makePillNonActivating), so there's one outline only.
	s.body = container.NewVBox(s.menu, s.row, s.msgBox)
	s.win.SetContent(container.NewStack(bg, container.NewPadded(s.body)))
	s.refreshChoice()
}

// showPillWindow shows the pill without ever taking keyboard focus, then
// sizes and places it (bottom centre of the active window's screen).
// Must run on the Fyne thread.
func showPillWindow(w fyne.Window) {
	// GLFW focuses a window when it's first shown. Turn that off for the
	// pill only, and back on so every other window behaves as before.
	glfw.WindowHint(glfw.FocusOnShow, glfw.False)
	w.Show()
	glfw.WindowHint(glfw.FocusOnShow, glfw.True)
	makePillNonActivating(w)
}

// fit sizes the pill to its content and anchors it at the bottom centre
// of the screen it opened on. Called again whenever the content grows or
// shrinks (the Style menu, an error message).
func (s *pillSession) fit() {
	w := s.win
	size := w.Content().MinSize()
	if size.Width < 260 {
		size.Width = 260
	}
	w.Resize(size)
	// A word-wrapped message only knows how many lines it needs once it has
	// its width, so measure again after the first resize.
	if h := w.Content().MinSize().Height; h > size.Height {
		size.Height = h
		w.Resize(size)
	}
	placePill(w, size)
	// Fyne can apply the resize a frame later, growing the window downward
	// from where we just put it. Place it once more after that lands.
	// (Skipped if the pill closed in the meantime.)
	time.AfterFunc(80*time.Millisecond, func() {
		fyne.Do(func() {
			if !s.closed {
				placePill(w, size)
			}
		})
	})
}

// choose sets the finish for THIS recording only (Settings keeps its own).
func (s *pillSession) choose(finish, style string) {
	s.mu.Lock()
	s.finish = finish
	if style != "" {
		s.style = style
	}
	style = s.style
	s.mu.Unlock()
	s.refreshChoice()
	// In Hands-free – polished, a Cleanup or Style click becomes the new
	// starting choice ("When you stop" in Settings), so the next recording
	// opens on it (T.J. #750, #757). Raw is only for this recording: raw
	// is its own mode. In Hands-free – raw nothing is remembered, so that
	// mode always starts on Raw.
	if s.polished && finish != pillFinishRaw {
		go s.saveChoice()
	}
}

// saveChoice stores the polished mode's starting choice in config.json,
// changing only those two fields of the live config. It reads the choice
// under the lock, not from the click that started it, so after two quick
// clicks the last one is what's saved whichever goroutine runs first.
func (s *pillSession) saveChoice() {
	configWriteMu.Lock()
	defer configWriteMu.Unlock()
	finish, style := s.chosen()
	if finish == pillFinishRaw {
		return // Raw is for this recording only
	}
	next := currentConfig()
	if next.PillFinish == finish && next.PillStyle == style {
		return
	}
	next.PillFinish, next.PillStyle = finish, style
	if err := next.Save(); err != nil {
		log.Printf("recording bar: saving the starting choice: %v", err)
	}
	appConfig.Store(&next)
}

// refreshChoice highlights the chosen finish. Fyne thread.
func (s *pillSession) refreshChoice() {
	s.mu.Lock()
	finish, style := s.finish, s.style
	s.mu.Unlock()
	for _, b := range []*widget.Button{s.rawBtn, s.cleanBtn, s.styleBtn} {
		b.Importance = widget.LowImportance
	}
	switch finish {
	case pillFinishCleanup:
		s.cleanBtn.Importance = widget.HighImportance
	case pillFinishStyle:
		s.styleBtn.Importance = widget.HighImportance
	default:
		s.rawBtn.Importance = widget.HighImportance
	}
	label := "Style ▾"
	if finish == pillFinishStyle {
		label = pillStyleLabel(style) + " ▾"
	}
	s.styleBtn.SetText(label)
	s.rawBtn.Refresh()
	s.cleanBtn.Refresh()
	s.styleBtn.Refresh()
}

// toggleMenu opens or closes the Style menu above the row. Fyne thread.
func (s *pillSession) toggleMenu() {
	if s.menu.Visible() {
		s.menu.Hide()
	} else {
		s.menu.Show()
	}
	s.fit()
}

// chosen returns the finish and style picked for this recording.
func (s *pillSession) chosen() (finish, style string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.finish, s.style
}

// cancel is the X button and Esc: throw the recording away.
func (s *pillSession) cancel() {
	s.cancelOnce.Do(func() { close(s.cancelCh) })
}

func (s *pillSession) cancelled() <-chan struct{} { return s.cancelCh }

// setLevel moves the level bar. Called on the recorder's thread for every
// audio frame, so it hands at most ~20 updates a second to the Fyne thread.
func (s *pillSession) setLevel(rms float64) {
	now := time.Now()
	if now.Sub(s.lastLevel) < 50*time.Millisecond {
		return
	}
	s.lastLevel = now
	// Loudness on a log scale: about 100 RMS (a quiet room) is empty,
	// about 5000 (loud speech) is full.
	frac := 0.0
	if rms > 100 {
		frac = math.Log10(rms/100) / math.Log10(50)
	}
	frac = math.Max(0, math.Min(1, frac))
	fyne.Do(func() { s.levelBar.Resize(fyne.NewSize(float32(40*frac), 8)) })
}

// showMessage swaps the row for a line of text ("Working…" or an error).
// Safe from any goroutine.
func (s *pillSession) showMessage(text string) {
	fyne.Do(func() {
		s.menu.Hide()
		s.row.Hide()
		s.status.SetText(shortMessage(text))
		s.status.Show()
		s.msgClose.Show()
		s.msgBox.Show()
		s.fit()
	})
}

// showWarning shows a problem while the recording keeps going (the speech
// server failing mid-recording): the row stays, the text appears under it.
func (s *pillSession) showWarning(text string) {
	fyne.Do(func() {
		s.status.SetText(shortMessage(text))
		s.status.Show()
		s.msgBox.Show()
		s.fit()
	})
}

// close removes the pill. Safe from any goroutine; waits until it's gone.
func (s *pillSession) close() {
	done := make(chan struct{})
	fyne.Do(func() {
		s.closed = true
		if pillOpen == s {
			pillOpen = nil
		}
		s.win.Close()
		close(done)
	})
	<-done
}

// ---- The recording flow ----

// pillSpeechFailedText is shown when the speech server stops answering
// mid-recording (charter item B).
const pillSpeechFailedText = "Speech server stopped responding; the rest wasn't transcribed."

// pillNoServerText is shown when no speech server is set up at all.
const pillNoServerText = "No speech server is set up. Add it in Settings → Dictation."

// pillCollector gathers the transcript while the user talks.
type pillCollector struct {
	mu           sync.Mutex
	parts        []string
	speechFailed bool
	notSetUp     bool // no speech server in Settings
	done         chan struct{}
}

func (c *pillCollector) text() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return strings.Join(c.parts, " ")
}

func (c *pillCollector) failed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.speechFailed
}

// startPillConsumer transcribes chunks serially, in order, as they arrive.
// After the first speech-server failure it stops sending audio (the server
// is down) and keeps only what got through.
func startPillConsumer(rec *ChunkedRecorder, sess *pillSession) *pillCollector {
	c := &pillCollector{done: make(chan struct{})}
	cfg := currentConfig()
	go func() {
		defer close(c.done)
		if !speechConfigured(cfg) {
			c.mu.Lock()
			c.notSetUp = true
			c.mu.Unlock()
			sess.showWarning(pillNoServerText)
			for range rec.Chunks() {
			}
			log.Print("recording bar: transcribe skipped: speech server not set (Settings → Dictation)")
			return
		}
		for chunk := range rec.Chunks() {
			if c.failed() {
				continue // drain; the server already failed once
			}
			text, ok, err := transcribeChunkErr(cfg, chunk)
			if err != nil {
				c.mu.Lock()
				c.speechFailed = true
				c.mu.Unlock()
				sess.showWarning(pillSpeechFailedText)
				continue
			}
			if ok {
				c.mu.Lock()
				c.parts = append(c.parts, text)
				c.mu.Unlock()
			}
		}
	}()
	return c
}

// runPillDictation is one helper-pill recording, from the press that starts
// it to the paste (or the cancel). Runs on the dictation hotkey's goroutine,
// so no second recording can start until it returns.
func runPillDictation(hk *platformHotkey, debounceWindow time.Duration) {
	cfg := currentConfig()
	waitForRelease(hk, debounceWindow) // consume the press that started it

	sess := openPill(cfg)
	log.Print("recording bar: recording started")
	esc, escDone := registerPillEsc(sess.cancel)
	startRecordingIndicator()
	rec := StartChunkedRecordingWithLevel(cfg.SilenceDurationMs, sess.setLevel)
	col := startPillConsumer(rec, sess)

	cancelled := false
	select {
	case <-hk.Keydown():
		waitForRelease(hk, debounceWindow)
		log.Print("recording bar: hotkey — stopping")
	case <-sess.cancelled():
		cancelled = true
		log.Print("recording bar: cancelled (X or Esc) — discarding")
	}
	// Esc stays claimed until the pill closes: X and Esc cancel at any
	// time, including "Working…" (T.J., #574).
	defer unregisterPillEsc(esc, escDone)

	// From here until the pill closes, presses of the hotkey are ignored,
	// so a quick double press can't start a second recording on top.
	stopIgnoring := ignoreHotkeyPresses(hk)
	defer stopIgnoring()

	if _, err := rec.Stop(); err != nil {
		log.Printf("recording bar: recording failed: %v", err)
	}
	stopRecordingIndicator()
	<-col.done

	if isClosed(sess.cancelled()) {
		cancelled = true
	}
	if cancelled {
		sess.close()
		return
	}

	text := strings.TrimSpace(col.text())
	speechFailed := col.failed()
	if text == "" {
		// Silence, only a known Whisper hallucination, or nothing got
		// through before the server failed: paste nothing, no AI call.
		switch {
		case col.notSetUp:
			sess.showMessage(pillNoServerText)
			waitOrCancel(sess, 4*time.Second)
		case speechFailed:
			sess.showMessage(pillSpeechFailedText)
			waitOrCancel(sess, 3*time.Second)
		}
		log.Print("recording bar: nothing said; nothing pasted")
		sess.close()
		return
	}

	finish, style := sess.chosen()
	if speechFailed {
		finish = pillFinishRaw // B: paste what got through, as Raw
	}
	out, errText := text, ""
	if finish != pillFinishRaw {
		option := "cleanup"
		if finish == pillFinishStyle {
			option = style
		}
		sess.showMessage("Working…")
		type result struct {
			out string
			err error
		}
		resCh := make(chan result, 1)
		go func() {
			o, e := transformText(option, text)
			resCh <- result{o, e}
		}()
		var r result
		select {
		case r = <-resCh:
		case <-sess.cancelled():
			// Cancelled while the AI works: throw it all away. The AI call
			// finishes on its own (bounded by its timeout) and is ignored.
			log.Print("recording bar: cancelled during Working… — discarding")
			sess.close()
			return
		}
		res, err := r.out, r.err
		if err != nil || strings.TrimSpace(res) == "" {
			// A: the AI failed or timed out — paste what was said instead.
			log.Printf("recording bar: %s failed, pasting raw text: %v", option, err)
			errText = "The AI step failed, so what you said was pasted as is."
			if err != nil {
				errText = "The AI step failed (" + err.Error() + "), so what you said was pasted as is."
			}
		} else {
			out = strings.TrimSpace(res)
		}
	}
	if speechFailed {
		errText = pillSpeechFailedText
	}

	if isClosed(sess.cancelled()) {
		log.Print("recording bar: cancelled — discarding")
		sess.close()
		return
	}
	pastePillText(out)
	log.Printf("recording bar: pasted %d chars (%s)", len(out), finish)
	if errText != "" {
		sess.showMessage(errText)
		waitOrCancel(sess, 4*time.Second) // X / Esc closes the message early
	}
	sess.close()
}

// pastePillText pastes the finished text once, at the cursor of the app in
// front now (the pill never took focus, so that's where the user is typing).
func pastePillText(text string) {
	if clipboardOnly() {
		if err := writeClipboardText(text); err != nil {
			log.Printf("recording bar: clipboard write failed: %v", err)
			return
		}
		noticeClipboardReady()
		return
	}
	if err := Paste(text); err != nil {
		log.Printf("recording bar: paste failed: %v", err)
	}
}

// ignoreHotkeyPresses swallows presses of hk until the returned stop func
// is called. The hotkey library queues every press, so without this a press
// during "Working…" would start a new recording the moment we return.
func ignoreHotkeyPresses(hk *platformHotkey) (stop func()) {
	quit := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		for {
			select {
			case <-hk.Keydown():
				log.Print("recording bar: hotkey ignored while finishing")
			case <-hk.Keyup():
			case <-quit:
				return
			}
		}
	}()
	return func() { close(quit); <-finished }
}

// registerPillEsc claims Esc (no modifier keys) only while the pill is
// recording; any other time Esc reaches your app as usual. A press calls
// onEsc. Returns nil if Esc couldn't be claimed (the X still works). The
// done channel ends the watcher: on the Mac, unregistering doesn't close
// the hotkey's channel, so without it each recording would leave one
// goroutine waiting forever.
func registerPillEsc(onEsc func()) (*platformHotkey, chan struct{}) {
	done := make(chan struct{})
	hk := newPlatformHotkey(nil, pillEscKey)
	if err := registerPlatformHotkey(hk); err != nil {
		log.Printf("recording bar: could not claim Esc (the X still cancels): %v", err)
		return nil, done
	}
	go func() {
		select {
		case _, ok := <-hk.Keydown():
			if ok {
				onEsc()
			}
		case <-done:
		}
	}()
	return hk, done
}

func unregisterPillEsc(hk *platformHotkey, done chan struct{}) {
	close(done)
	if hk == nil {
		return
	}
	if err := unregisterPlatformHotkey(hk); err != nil {
		log.Printf("recording bar: releasing Esc: %v", err)
	}
}

// isClosed reports whether ch has been closed, without blocking.
func isClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// waitOrCancel shows a message for d, or less if the user cancels (X/Esc).
func waitOrCancel(sess *pillSession, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-sess.cancelled():
	}
}
