package main

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
)

// ---- isolation: no test may ever claim a real system-wide hotkey ----
//
// Two independent layers:
//  1. isolateHotkeys swaps the register/unregister seams for a stub, and on
//     cleanup (which also runs after a failed assertion) first joins all
//     hotkey work (the Mac's background job worker, then every hotkey loop
//     goroutine) and only then restores the real functions. If that work
//     can't be joined, the stubs are left in place.
//  2. Inside a test binary the real platform functions refuse to run at all
//     (nativeHotkeysBlocked); each test checks that none was even attempted.

type hotkeyStub struct {
	mu          sync.Mutex
	err         error         // what register returns
	block       chan struct{} // a test's hold on register, if any
	registers   int
	unregisters int

	// abort releases every register call that is (or will be) waiting on a
	// hold, whichever channel it copied. Closed once, by releaseAll.
	abort     chan struct{}
	abortOnce sync.Once
}

func newHotkeyStub(err error) *hotkeyStub {
	return &hotkeyStub{err: err, abort: make(chan struct{})}
}

func (s *hotkeyStub) register(*platformHotkey) error {
	s.mu.Lock()
	s.registers++
	err, block := s.err, s.block
	s.mu.Unlock()
	if block != nil {
		select {
		case <-block:
		case <-s.abort:
		}
	}
	return err
}

func (s *hotkeyStub) registerCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.registers
}

// releaseAll frees every held register call, now and later. Cleanup calls
// it so an early return or failed assertion can't strand a loop.
func (s *hotkeyStub) releaseAll() { s.abortOnce.Do(func() { close(s.abort) }) }

func (s *hotkeyStub) unregister(*platformHotkey) error {
	s.mu.Lock()
	s.unregisters++
	s.mu.Unlock()
	return nil
}

func (s *hotkeyStub) set(err error, block chan struct{}) {
	s.mu.Lock()
	s.err, s.block = err, block
	s.mu.Unlock()
}

func resetHotkeyGlobals() {
	hotkeyStatusMu.Lock()
	hotkeyStatuses = map[string]hotkeyStatus{}
	hotkeyStatusMu.Unlock()
	hotkeysMu.Lock()
	hotkeysSuspended = 0
	hotkeysMu.Unlock()
}

func isolateHotkeys(t *testing.T, regErr error) *hotkeyStub {
	t.Helper()
	cfg := DefaultConfig()
	appConfig.Store(&cfg)
	resetHotkeyGlobals()
	stub := newHotkeyStub(regErr)
	oldReg, oldUnreg := registerHotkeyFn, unregisterHotkeyFn
	nativeBefore := nativeHotkeyAttempts.Load()
	registerHotkeyFn, unregisterHotkeyFn = stub.register, stub.unregister
	// UI work posted from hotkey goroutines is queued and run on the test
	// goroutine by settle(), the way Fyne runs it on its own thread.
	oldPost := postToUI
	uiQueue = make(chan func(), 1024)
	postToUI = func(fn func()) { uiQueue <- fn }
	t.Cleanup(func() {
		stub.releaseAll() // never leave a loop blocked in register
		if !joinHotkeyWork(t) {
			t.Error("hotkey work still running at cleanup; the stubs stay installed")
			return
		}
		hotkeysMu.Lock()
		suspended := hotkeysSuspended
		hotkeysMu.Unlock()
		if suspended != 0 {
			t.Errorf("hotkeys left paused (%d): a pause had no matching resume", suspended)
		}
		resetHotkeyGlobals()
		if n := nativeHotkeyAttempts.Load() - nativeBefore; n != 0 {
			t.Errorf("%d attempt(s) reached the real OS hotkey functions", n)
		}
		registerHotkeyFn, unregisterHotkeyFn = oldReg, oldUnreg
		postToUI = oldPost
	})
	return stub
}

// joinHotkeyWork waits until no hotkey job or loop is running: first the
// job worker (macOS queues pause/resume there), then every loop goroutine,
// stopping any that is still waiting for presses. It also serializes the
// test with work those goroutines did (status listeners touching widgets).
func joinHotkeyWork(t *testing.T) bool {
	t.Helper()
	if reregisterOffUIThread {
		drained := make(chan struct{})
		hotkeyOp(func() { close(drained) })
		select {
		case <-drained:
		case <-time.After(5 * time.Second):
			return false
		}
	}
	hotkeysMu.Lock()
	var dones []chan struct{}
	for _, l := range hotkeyLoops {
		if l.stop != nil {
			close(l.stop)
			l.stop = nil
		}
		if l.done != nil {
			dones = append(dones, l.done)
		}
	}
	hotkeysMu.Unlock()
	for _, d := range dones {
		select {
		case <-d:
		case <-time.After(5 * time.Second):
			return false
		}
	}
	return true
}

func TestNativeHotkeysBlockedInTests(t *testing.T) {
	before := nativeHotkeyAttempts.Load()
	if err := registerPlatformHotkey(nil); !errors.Is(err, errNativeHotkeysBlocked) {
		t.Fatalf("register reached the OS: %v", err)
	}
	if err := unregisterPlatformHotkey(nil); !errors.Is(err, errNativeHotkeysBlocked) {
		t.Fatalf("unregister reached the OS: %v", err)
	}
	if nativeHotkeyAttempts.Load()-before != 2 {
		t.Fatal("blocked attempts are not counted")
	}
}

// Cleanup must free a registration the test was still holding when it ended
// early (a return or a failed assertion take the same cleanup path).
func TestCleanupReleasesHeldRegistration(t *testing.T) {
	var held chan struct{}
	t.Run("ends early while holding", func(t *testing.T) {
		stub := isolateHotkeys(t, errors.New("stub"))
		held = make(chan struct{}) // never closed by the test
		stub.set(errors.New("stub"), held)
		hotkeysMu.Lock()
		hotkeyLoops[2].start()
		hotkeysMu.Unlock()
		// Wait until the loop is really inside register, holding.
		deadline := time.Now().Add(2 * time.Second)
		for stub.registerCalls() == 0 {
			if time.Now().After(deadline) {
				t.Fatal("the loop never reached register")
			}
			time.Sleep(time.Millisecond)
		}
		// Return without releasing: cleanup has to.
	})
	if t.Failed() {
		t.Fatal("cleanup did not release the held registration")
	}
	select {
	case <-hotkeyLoops[2].done:
	default:
		t.Fatal("the loop is still running after cleanup")
	}
	if registerHotkeyFn == nil || unregisterHotkeyFn == nil {
		t.Fatal("seams not restored")
	}
}

func TestStubReleaseAllFreesCopiedHold(t *testing.T) {
	stub := newHotkeyStub(nil)
	stub.set(nil, make(chan struct{}))
	returned := make(chan struct{})
	go func() { stub.register(nil); close(returned) }()
	// Let it copy the hold and wait, then swap the field: that alone must
	// not be what frees it.
	time.Sleep(20 * time.Millisecond)
	stub.set(nil, nil)
	select {
	case <-returned:
		t.Fatal("freed by changing the field; the test is not exercising the copied hold")
	case <-time.After(20 * time.Millisecond):
	}
	stub.releaseAll()
	stub.releaseAll() // idempotent
	select {
	case <-returned:
	case <-time.After(2 * time.Second):
		t.Fatal("releaseAll did not free a waiter on the copied hold")
	}
}

// ---- registration status ----

func TestClaimHotkeyRecordsRealResult(t *testing.T) {
	stub := isolateHotkeys(t, errors.New("stub refusal"))
	mods, key := []string{"Ctrl", "Alt"}, "Space"

	if hk := claimHotkey(hotkeyActionRewrite, mods, key); hk != nil {
		t.Fatal("a refused registration must return nil")
	}
	st := getHotkeyStatus(hotkeyActionRewrite)
	if st.State != hotkeyFailed || !st.failed() || !st.forChord(mods, key) {
		t.Fatalf("refused: got %+v", st)
	}
	if !strings.Contains(st.problem(), hotkeyLabel(mods, key)) {
		t.Fatalf("the problem must name the chord as the UI shows it: %q", st.problem())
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

	stub.set(nil, nil)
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
	if !st.failed() || st.problem() == "" {
		t.Fatal("in-use is a failure with a reason")
	}
}

// start() marks the action pending before it returns, so a watch begun right
// after (the startup check, Settings' Save) can't read the old result.
func TestStartMarksPendingBeforeReturning(t *testing.T) {
	stub := isolateHotkeys(t, errors.New("stub"))
	release := make(chan struct{})
	stub.set(errors.New("stub"), release)
	setHotkeyStatus(hotkeyActionRewrite, hotkeyStatus{State: hotkeyOK})
	hotkeysMu.Lock()
	hotkeyLoops[2].start()
	hotkeysMu.Unlock()
	if st := getHotkeyStatus(hotkeyActionRewrite); st.State != hotkeyPending {
		t.Fatalf("right after start: %+v", st)
	}
	close(release)
	if !joinHotkeyWork(t) {
		t.Fatal("loop did not finish")
	}
	if st := getHotkeyStatus(hotkeyActionRewrite); st.State != hotkeyFailed {
		t.Fatalf("after the attempt: %+v", st)
	}
}

// A changed chord is marked pending by reregisterChangedHotkeys before it
// hands the job off (on the Mac the job runs later, on the worker).
func TestReregisterMarksPendingFirst(t *testing.T) {
	isolateHotkeys(t, errors.New("stub"))
	old := currentConfig()
	next := old
	next.RewriteHotkeyModifiers, next.RewriteHotkeyKey = []string{"Ctrl", "Alt"}, "Space"
	setHotkeyStatus(hotkeyActionRewrite, hotkeyStatus{State: hotkeyOK})
	// While paused, the job itself does nothing, so only the up-front mark
	// can make this pending.
	hotkeysMu.Lock()
	hotkeysSuspended = 1
	hotkeysMu.Unlock()
	appConfig.Store(&next)
	reregisterChangedHotkeys(old, next)
	if st := getHotkeyStatus(hotkeyActionRewrite); st.State != hotkeyPending {
		t.Fatalf("not marked pending: %+v", st)
	}
	if st := getHotkeyStatus(hotkeyActionCleanup); st.State != "" {
		t.Fatalf("an unchanged hotkey was touched: %+v", st)
	}
	settle(t)
	hotkeysMu.Lock()
	hotkeysSuspended = 0
	hotkeysMu.Unlock()
}

func TestWatchHotkeysLateResults(t *testing.T) {
	isolateHotkeys(t, nil)
	for _, late := range []hotkeyStatus{{State: hotkeyOK}, {State: hotkeyInUse}} {
		setHotkeyStatus(hotkeyActionRewrite, hotkeyStatus{State: hotkeyPending})
		slow, settled := make(chan struct{}), make(chan struct{})
		cancel := watchHotkeys([]string{hotkeyActionRewrite}, 20*time.Millisecond,
			func() { close(slow) }, func() { close(settled) })
		select {
		case <-slow:
		case <-time.After(2 * time.Second):
			t.Fatal("slow callback not called while pending")
		}
		select {
		case <-settled:
			t.Fatal("a timeout must not count as settled")
		case <-time.After(50 * time.Millisecond):
		}
		if r := reportHotkeys([]string{hotkeyActionRewrite}); len(r.pending) != 1 || len(r.failed) != 0 {
			t.Fatalf("pending must be neither success nor failure: %+v", r)
		}
		setHotkeyStatus(hotkeyActionRewrite, late)
		select {
		case <-settled:
		case <-time.After(2 * time.Second):
			t.Fatalf("late %s result never delivered", late.State)
		}
		r := reportHotkeys([]string{hotkeyActionRewrite})
		if (late.State == hotkeyInUse) != (len(r.failed) == 1) || len(r.pending) != 0 {
			t.Fatalf("late %s: report %+v", late.State, r)
		}
		cancel()
	}

	// Cancelled while pending: neither callback runs afterwards.
	setHotkeyStatus(hotkeyActionCleanup, hotkeyStatus{State: hotkeyPending})
	called := make(chan struct{}, 2)
	cancel := watchHotkeys([]string{hotkeyActionCleanup}, time.Hour,
		func() { called <- struct{}{} }, func() { called <- struct{}{} })
	cancel()
	setHotkeyStatus(hotkeyActionCleanup, hotkeyStatus{State: hotkeyOK})
	select {
	case <-called:
		t.Fatal("callback after cancel")
	case <-time.After(50 * time.Millisecond):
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
	if !all.canDictate || all.problem != "" || !strings.Contains(all.steps, dictKeys) || !strings.Contains(all.steps, cleanKeys) {
		t.Fatalf("all working: %+v", all)
	}

	badDict := dict
	badDict.State = hotkeyInUse
	r := tryItText(c, badDict, clean)
	if r.canDictate || strings.Contains(r.steps, dictKeys) || r.problem == "" {
		t.Fatalf("dictation failed but is still offered: %+v", r)
	}

	badClean := clean
	badClean.State = hotkeyFailed
	r = tryItText(c, dict, badClean)
	if !r.canDictate || strings.Contains(r.steps, cleanKeys) || r.problem == "" {
		t.Fatalf("cleanup failed but is still offered: %+v", r)
	}

	pending := dict
	pending.State = hotkeyPending
	r = tryItText(c, pending, clean)
	if r.canDictate || strings.Contains(r.steps, dictKeys) || r.problem != "" {
		t.Fatalf("a pending hotkey must not be offered or blamed: %+v", r)
	}
}

func TestHotkeyStartupNotice(t *testing.T) {
	isolateHotkeys(t, nil)
	if title, _ := hotkeyStartupNotice("Settings"); title != "" {
		t.Fatal("no notice when nothing failed")
	}
	setHotkeyStatus(hotkeyActionRewrite, hotkeyStatus{Mods: []string{"Ctrl", "Alt"}, Key: "Space", State: hotkeyInUse})
	title, text := hotkeyStartupNotice("Settings")
	if title == "" || !strings.Contains(text, hotkeyActionLabel(hotkeyActionRewrite)) || !strings.Contains(text, "Settings") {
		t.Fatalf("notice must name the hotkey and what is being opened: %q / %q", title, text)
	}
	if got := hotkeySettingsTab(hotkeyActionRewrite); got != "Rewrite" {
		t.Fatalf("Rewrite's hotkey is on the %q tab", got)
	}
}

// ---- the hotkey field (picker) ----
//
// The fields' real pause/resume run (against the stub): stopping a listen
// restarts the hotkey loops, whose results reach the field through its status
// listener. Under Fyne's test driver that listener runs on the loop's
// goroutine, so each test joins the hotkey work before it reads the field.

func newTestField(t *testing.T, action string, mods []string, key string) *hotkeyField {
	t.Helper()
	test.NewTempApp(t)
	var w fyne.Window
	f := newHotkeyField(action, mods, key, func() fyne.Window { return w })
	w = test.NewTempWindow(t, f.box)
	t.Cleanup(f.detach)
	return f
}

// uiQueue holds UI work posted by hotkey goroutines during a test.
var uiQueue chan func()

// settle joins all hotkey work, then runs the UI work it posted, on the
// test goroutine (the stand-in for Fyne's thread).
func settle(t *testing.T) {
	t.Helper()
	if !joinHotkeyWork(t) {
		t.Fatal("hotkey work did not finish")
	}
	for {
		select {
		case fn := <-uiQueue:
			fn()
		default:
			return
		}
	}
}

func down(c *keyCatcher, k fyne.KeyName) { c.KeyDown(&fyne.KeyEvent{Name: k}) }
func up(c *keyCatcher, k fyne.KeyName)   { c.KeyUp(&fyne.KeyEvent{Name: k}) }

// When the keys reach the window, Ctrl+Alt+Space is recorded like any other
// chord: the picker itself doesn't drop it.
func TestPickerRecordsCtrlAltSpace(t *testing.T) {
	isolateHotkeys(t, errors.New("stub"))
	f := newTestField(t, hotkeyActionRewrite, []string{"Ctrl"}, "Backtick")
	idle := f.label.Text
	f.startListening()
	settle(t)
	down(f.catcher, desktop.KeyControlLeft)
	down(f.catcher, desktop.KeyAltLeft)
	if f.label.Text == idle || !strings.Contains(f.label.Text, modifierLabel("Alt")) {
		t.Fatalf("held modifiers are not shown while listening: %q", f.label.Text)
	}
	down(f.catcher, fyne.KeySpace)
	settle(t)
	if f.catcher.listening {
		t.Fatal("still listening after a full chord")
	}
	if strings.Join(f.Modifiers(), "+") != "Ctrl+Alt" || f.Key() != "Space" {
		t.Fatalf("recorded %v %q", f.Modifiers(), f.Key())
	}
}

// Only modifiers arrive, then all are released: say so, don't wait silently.
func TestPickerSaysWhenLastKeyNeverArrives(t *testing.T) {
	isolateHotkeys(t, errors.New("stub"))
	f := newTestField(t, hotkeyActionRewrite, []string{"Ctrl"}, "Backtick")
	f.startListening()
	settle(t)
	down(f.catcher, desktop.KeyControlLeft)
	down(f.catcher, desktop.KeyAltLeft)
	up(f.catcher, desktop.KeyAltLeft)
	if !f.catcher.listening {
		t.Fatal("stopped while a modifier is still held")
	}
	up(f.catcher, desktop.KeyControlLeft)
	settle(t)
	if f.catcher.listening {
		t.Fatal("still waiting silently after every key was released")
	}
	if !f.message.Visible() || !strings.Contains(f.message.Text, modifierLabel("Alt")) {
		t.Fatalf("no message naming the keys that arrived: visible=%v %q", f.message.Visible(), f.message.Text)
	}
	if f.Key() != "Backtick" || strings.Join(f.Modifiers(), "+") != "Ctrl" {
		t.Fatal("the old chord must be kept")
	}
	if f.button.Disabled() || f.choose.Disabled() {
		t.Fatal("buttons must be usable again")
	}
}

// Focus lost mid-press: also said. A plain click-away stays quiet.
func TestPickerSaysWhenFocusLostMidPress(t *testing.T) {
	isolateHotkeys(t, errors.New("stub"))
	f := newTestField(t, hotkeyActionRewrite, []string{"Ctrl"}, "Backtick")
	f.startListening()
	settle(t)
	down(f.catcher, desktop.KeyControlLeft)
	f.catcher.FocusLost()
	settle(t)
	if f.catcher.listening || !f.message.Visible() {
		t.Fatalf("listening=%v message visible=%v", f.catcher.listening, f.message.Visible())
	}

	f.startListening()
	settle(t)
	f.catcher.FocusLost()
	settle(t)
	if f.catcher.listening || f.message.Visible() {
		t.Fatalf("quiet cancel: listening=%v message=%q", f.catcher.listening, f.message.Text)
	}
}

// A field shows its saved chord's real registration result when it arrives
// from the background hotkey loop, and not for a different (unsaved) chord.
func TestFieldFollowsBackgroundRegistration(t *testing.T) {
	isolateHotkeys(t, errors.New("stub refusal"))
	cfg := currentConfig()
	f := newTestField(t, hotkeyActionRewrite, cfg.RewriteHotkeyModifiers, cfg.RewriteHotkeyKey)
	if f.status.Visible() {
		t.Fatal("no problem shown before any result")
	}
	f.startListening()
	settle(t)
	f.stopListening("") // resumes: the loops register again in the background
	settle(t)
	if !f.status.Visible() || !strings.Contains(f.status.Text, hotkeyLabel(cfg.RewriteHotkeyModifiers, cfg.RewriteHotkeyKey)) {
		t.Fatalf("background failure not shown: visible=%v %q", f.status.Visible(), f.status.Text)
	}
	f.record([]string{"Ctrl", "Shift"}, "F9") // picked, not saved yet
	if f.status.Visible() {
		t.Fatal("a not-yet-saved chord must not show the old chord's problem")
	}
}

// The Choose… route records a chord without the keyboard, through the same
// checks as pressing it.
func TestChooserRoute(t *testing.T) {
	isolateHotkeys(t, errors.New("stub"))
	f := newTestField(t, hotkeyActionRewrite, []string{"Ctrl"}, "Backtick")
	f.openChooser()
	f.record([]string{"Ctrl", "Alt"}, "Space")
	if f.Key() != "Space" || strings.Join(f.Modifiers(), "+") != "Ctrl+Alt" {
		t.Fatal("chooser pick not recorded")
	}
	f.record(nil, "F9")
	if f.Key() != "Space" || !f.message.Visible() {
		t.Fatal("a pick without a modifier must be refused with a message")
	}
}
