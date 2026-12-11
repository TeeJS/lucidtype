package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
)

// resetHotkeyState clears recorded statuses and makes every registration
// fail with stubErr, so no test ever claims a real system-wide hotkey (the
// hotkey loops started by resumeHotkeys go through claimHotkey too).
func resetHotkeyState(t *testing.T, stubErr error) {
	t.Helper()
	cfg := DefaultConfig()
	appConfig.Store(&cfg)
	hotkeyStatusMu.Lock()
	hotkeyStatuses = map[string]hotkeyStatus{}
	hotkeyStatusMu.Unlock()
	old := registerHotkeyFn
	registerHotkeyFn = func(*platformHotkey) error { return stubErr }
	t.Cleanup(func() { registerHotkeyFn = old })
}

func TestClaimHotkeyRecordsRealResult(t *testing.T) {
	stubFail := errors.New("stub refusal")
	resetHotkeyState(t, stubFail)

	if hk := claimHotkey(hotkeyActionRewrite, []string{"Ctrl", "Alt"}, "Space"); hk != nil {
		t.Fatal("a refused registration must return nil")
	}
	st := getHotkeyStatus(hotkeyActionRewrite)
	if st.State != hotkeyFailed || st.Err != "stub refusal" || !st.failed() {
		t.Fatalf("refused: got %+v", st)
	}
	if !strings.Contains(st.problem(), "Ctrl + Alt + Space") {
		t.Fatalf("problem should name the chord: %q", st.problem())
	}

	// No modifier and an unknown key are config problems, not OS refusals.
	claimHotkey(hotkeyActionCleanup, nil, "Space")
	if st := getHotkeyStatus(hotkeyActionCleanup); st.State != hotkeyInvalid {
		t.Fatalf("no modifier: got %+v", st)
	}
	claimHotkey(hotkeyActionCleanup, []string{"Ctrl"}, "NoSuchKey")
	if st := getHotkeyStatus(hotkeyActionCleanup); st.State != hotkeyInvalid {
		t.Fatalf("bad key: got %+v", st)
	}

	// Success.
	registerHotkeyFn = func(*platformHotkey) error { return nil }
	if hk := claimHotkey(hotkeyActionDictation, []string{"Ctrl"}, "Backtick"); hk == nil {
		t.Fatal("a successful registration must return the hotkey")
	}
	if st := getHotkeyStatus(hotkeyActionDictation); st.State != hotkeyOK || st.failed() || st.problem() != "" {
		t.Fatalf("ok: got %+v", st)
	}

	got := failedHotkeys()
	if len(got) != 2 || got[0] != hotkeyActionCleanup || got[1] != hotkeyActionRewrite {
		t.Fatalf("failedHotkeys = %v", got)
	}
}

func TestHotkeyStatusForChord(t *testing.T) {
	st := hotkeyStatus{Mods: []string{"Ctrl", "Alt"}, Key: "Space", State: hotkeyInUse}
	if !st.forChord([]string{"Ctrl", "Alt"}, "Space") || st.forChord([]string{"Ctrl"}, "Space") {
		t.Fatal("forChord must match exactly the registered chord")
	}
	if !strings.Contains(st.problem(), "already in use by another program") {
		t.Fatalf("in-use wording: %q", st.problem())
	}
}

func TestWhenHotkeysSettled(t *testing.T) {
	resetHotkeyState(t, nil)
	setHotkeyStatus(hotkeyActionRewrite, hotkeyStatus{State: hotkeyPending})
	done := make(chan struct{})
	whenHotkeysSettled([]string{hotkeyActionRewrite}, 5*time.Second, func() { close(done) })
	select {
	case <-done:
		t.Fatal("settled while still pending")
	case <-time.After(50 * time.Millisecond):
	}
	setHotkeyStatus(hotkeyActionRewrite, hotkeyStatus{State: hotkeyInUse})
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("not called once the result arrived")
	}

	// Never settles: the timeout still calls done.
	setHotkeyStatus(hotkeyActionCleanup, hotkeyStatus{State: hotkeyPending})
	done2 := make(chan struct{})
	whenHotkeysSettled([]string{hotkeyActionCleanup}, 50*time.Millisecond, func() { close(done2) })
	select {
	case <-done2:
	case <-time.After(2 * time.Second):
		t.Fatal("timeout did not call done")
	}
}

// start() marks the action pending before it returns, so a wait begun right
// after (the startup notice, Settings' Save) can't read the old result.
func TestStartMarksPendingBeforeReturning(t *testing.T) {
	resetHotkeyState(t, nil)
	release := make(chan struct{})
	registerHotkeyFn = func(*platformHotkey) error { <-release; return errors.New("stub") }
	setHotkeyStatus(hotkeyActionRewrite, hotkeyStatus{State: hotkeyOK})
	l := hotkeyLoops[2]
	l.start()
	if st := getHotkeyStatus(hotkeyActionRewrite); st.State != hotkeyPending {
		t.Fatalf("right after start: %+v", st)
	}
	close(release)
	<-l.done
	l.stop = nil
	if st := getHotkeyStatus(hotkeyActionRewrite); st.State != hotkeyFailed {
		t.Fatalf("after the attempt: %+v", st)
	}
}

func TestChangedHotkeyActions(t *testing.T) {
	a := DefaultConfig()
	b := a
	if got := changedHotkeyActions(a, b); len(got) != 0 {
		t.Fatalf("no change: %v", got)
	}
	b.RewriteHotkeyModifiers, b.RewriteHotkeyKey = []string{"Ctrl", "Alt"}, "Space"
	if got := changedHotkeyActions(a, b); len(got) != 1 || got[0] != hotkeyActionRewrite {
		t.Fatalf("rewrite change: %v", got)
	}
}

func TestTryItOnlyAdvertisesWorkingHotkeys(t *testing.T) {
	c := DefaultConfig()
	ok := func(m []string, k string) hotkeyStatus { return hotkeyStatus{Mods: m, Key: k, State: hotkeyOK} }
	dict := ok(c.HotkeyModifiers, c.HotkeyKey)
	clean := ok(c.CleanupHotkeyModifiers, c.CleanupHotkeyKey)
	dictKeys := hotkeyLabel(c.HotkeyModifiers, c.HotkeyKey)
	cleanKeys := hotkeyLabel(c.CleanupHotkeyModifiers, c.CleanupHotkeyKey)

	all := tryItText(c, dict, clean)
	if !all.canDictate || all.problem != "" || !strings.Contains(all.steps, "Hold "+dictKeys) || !strings.Contains(all.steps, cleanKeys) {
		t.Fatalf("all working: %+v", all)
	}

	badDict := dict
	badDict.State, badDict.Err = hotkeyInUse, "in use"
	r := tryItText(c, badDict, clean)
	if r.canDictate || strings.Contains(r.steps, "Hold") || !strings.Contains(r.problem, "Dictate hotkey isn't working") {
		t.Fatalf("dictation failed: %+v", r)
	}

	badClean := clean
	badClean.State, badClean.Err = hotkeyFailed, "boom"
	r = tryItText(c, dict, badClean)
	if !r.canDictate || strings.Contains(r.steps, cleanKeys) || !strings.Contains(r.problem, "Cleanup hotkey isn't working") {
		t.Fatalf("cleanup failed: %+v", r)
	}

	pending := dict
	pending.State = hotkeyPending
	r = tryItText(c, pending, clean)
	if r.canDictate || strings.Contains(r.steps, "Hold") || r.problem != "" {
		t.Fatalf("pending: %+v", r)
	}
}

func TestHotkeyStartupNotice(t *testing.T) {
	resetHotkeyState(t, nil)
	if title, _ := hotkeyStartupNotice(); title != "" {
		t.Fatal("no notice when nothing failed")
	}
	setHotkeyStatus(hotkeyActionRewrite, hotkeyStatus{Mods: []string{"Ctrl", "Alt"}, Key: "Space", State: hotkeyInUse})
	title, text := hotkeyStartupNotice()
	if title == "" || !strings.Contains(text, "Rewrite") || !strings.Contains(text, trayMenuWhere) {
		t.Fatalf("notice: %q / %q", title, text)
	}
	if got := hotkeyFixLabel(hotkeyActionRewrite); !strings.Contains(got, "Rewrite") || !strings.Contains(got, "Ctrl + Alt + Space") {
		t.Fatalf("fix label: %q", got)
	}
}

// ---- the hotkey field (picker) ----

func newTestField(t *testing.T, action string, mods []string, key string) (*hotkeyField, fyne.Window) {
	t.Helper()
	test.NewTempApp(t)
	var w fyne.Window
	f := newHotkeyField(action, mods, key, func() fyne.Window { return w })
	w = test.NewTempWindow(t, f.box)
	t.Cleanup(f.detach)
	return f, w
}

func down(c *keyCatcher, k fyne.KeyName) { c.KeyDown(&fyne.KeyEvent{Name: k}) }
func up(c *keyCatcher, k fyne.KeyName)   { c.KeyUp(&fyne.KeyEvent{Name: k}) }

// When the keys reach the window, Ctrl+Alt+Space is recorded like any other
// chord: the picker itself doesn't drop it.
func TestPickerRecordsCtrlAltSpace(t *testing.T) {
	resetHotkeyState(t, errors.New("stub"))
	f, _ := newTestField(t, hotkeyActionRewrite, []string{"Ctrl", "Alt"}, "Backtick")
	f.startListening()
	down(f.catcher, desktop.KeyControlLeft)
	down(f.catcher, desktop.KeyAltLeft)
	if got := f.label.Text; !strings.HasPrefix(got, "Ctrl + Alt + …") {
		t.Fatalf("held modifiers not shown while listening: %q", got)
	}
	down(f.catcher, fyne.KeySpace)
	if f.catcher.listening {
		t.Fatal("still listening after a full chord")
	}
	if strings.Join(f.Modifiers(), "+") != "Ctrl+Alt" || f.Key() != "Space" {
		t.Fatalf("recorded %v %q", f.Modifiers(), f.Key())
	}
}

// Only modifiers arrive, then all are released: say so, don't wait silently.
func TestPickerSaysWhenLastKeyNeverArrives(t *testing.T) {
	resetHotkeyState(t, errors.New("stub"))
	f, _ := newTestField(t, hotkeyActionRewrite, []string{"Ctrl", "Alt"}, "Backtick")
	f.startListening()
	down(f.catcher, desktop.KeyControlLeft)
	down(f.catcher, desktop.KeyAltLeft)
	up(f.catcher, desktop.KeyAltLeft)
	if !f.catcher.listening {
		t.Fatal("stopped while a modifier is still held")
	}
	up(f.catcher, desktop.KeyControlLeft)
	if f.catcher.listening {
		t.Fatal("still waiting silently after every key was released")
	}
	if !f.message.Visible() || !strings.Contains(f.message.Text, "Only Ctrl + Alt arrived") || !strings.Contains(f.message.Text, "Choose…") {
		t.Fatalf("message: visible=%v %q", f.message.Visible(), f.message.Text)
	}
	if f.Key() != "Backtick" {
		t.Fatal("the old chord must be kept")
	}
	if f.button.Disabled() || f.choose.Disabled() {
		t.Fatal("buttons must be usable again")
	}
}

// Focus lost mid-press (e.g. the keys went somewhere else): also said.
func TestPickerSaysWhenFocusLostMidPress(t *testing.T) {
	resetHotkeyState(t, errors.New("stub"))
	f, _ := newTestField(t, hotkeyActionRewrite, []string{"Ctrl"}, "Backtick")
	f.startListening()
	down(f.catcher, desktop.KeyControlLeft)
	f.catcher.FocusLost()
	if f.catcher.listening || !f.message.Visible() || !strings.Contains(f.message.Text, "lost the keyboard focus") {
		t.Fatalf("listening=%v message=%q", f.catcher.listening, f.message.Text)
	}

	// A plain click-away with nothing pressed stays quiet.
	f.startListening()
	f.catcher.FocusLost()
	if f.message.Visible() {
		t.Fatalf("quiet cancel showed %q", f.message.Text)
	}
}

// The line under the field shows the saved chord's real registration result,
// and not for a different (unsaved) chord.
func TestFieldShowsRegistrationProblem(t *testing.T) {
	resetHotkeyState(t, errors.New("stub"))
	f, _ := newTestField(t, hotkeyActionRewrite, []string{"Ctrl", "Alt"}, "Space")
	setHotkeyStatus(hotkeyActionRewrite, hotkeyStatus{Mods: []string{"Ctrl", "Alt"}, Key: "Space", State: hotkeyInUse, Err: "x"})
	f.refreshStatus()
	if !f.status.Visible() || !strings.Contains(f.status.Text, "already in use") || !strings.Contains(f.status.Text, "Press Change") {
		t.Fatalf("status: visible=%v %q", f.status.Visible(), f.status.Text)
	}
	f.record([]string{"Ctrl", "Shift"}, "Space") // picked, not saved yet
	if f.status.Visible() {
		t.Fatal("a not-yet-saved chord must not show the old chord's problem")
	}
}

// The Choose… route records a chord without the keyboard, through the same
// checks as pressing it.
func TestChooserRoute(t *testing.T) {
	resetHotkeyState(t, errors.New("stub"))
	f, _ := newTestField(t, hotkeyActionRewrite, []string{"Ctrl"}, "Backtick")
	f.record([]string{"Ctrl", "Alt"}, "Space")
	if f.Key() != "Space" {
		t.Fatal("record via chooser path failed")
	}
	f.record(nil, "Space")
	if f.Key() != "Space" || !f.message.Visible() || !strings.Contains(f.message.Text, "needs Ctrl") {
		t.Fatalf("no-modifier pick must be refused with a message: %q", f.message.Text)
	}
	f.openChooser() // builds and shows the list dialog without the keyboard
}
