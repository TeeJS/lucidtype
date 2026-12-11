package main

import (
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

// ---- the check after Save, once Settings may be closed ----
//
// Registration results are set directly (setHotkeyStatus), as the loops would;
// the notice and the windows the recovery opens are recorded, not shown.

type recoveryLog struct {
	notices  []string // "title|text"
	settings []string // actions Settings was opened at
	setup    int      // times setup was opened at its hotkey step
	settled  [][]string
	slow     [][]string
}

func isolateSavedCheck(t *testing.T, owner fyne.Window, open *fyne.Window, setupOpen *bool) *recoveryLog {
	t.Helper()
	isolateHotkeys(t, nil)
	rec := &recoveryLog{}
	saved := [...]any{hotkeyNoticeFn, openSettingsAtHotkeyFn, openSetupAtHotkeysFn, settingsWindowFn, setupOpenFn, savedCheckSlowAfter}
	hotkeyNoticeFn = func(title, text string, _ bool) { rec.notices = append(rec.notices, title+"|"+text) }
	openSettingsAtHotkeyFn = func(a string) { rec.settings = append(rec.settings, a) }
	openSetupAtHotkeysFn = func() { rec.setup++ }
	settingsWindowFn = func() fyne.Window { return *open }
	setupOpenFn = func() bool { return setupOpen != nil && *setupOpen }
	savedCheckSlowAfter = time.Hour
	t.Cleanup(func() {
		if savedCheckCancel != nil {
			savedCheckCancel()
			savedCheckCancel = nil
		}
		savedCheckGen = 0
		hotkeyNoticeFn = saved[0].(func(string, string, bool))
		openSettingsAtHotkeyFn = saved[1].(func(string))
		openSetupAtHotkeysFn = saved[2].(func())
		settingsWindowFn = saved[3].(func() fyne.Window)
		setupOpenFn = saved[4].(func() bool)
		savedCheckSlowAfter = saved[5].(time.Duration)
	})
	return rec
}

// runUIUntil runs posted UI work on the test goroutine until done() holds.
func runUIUntil(t *testing.T, done func() bool) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for !done() {
		select {
		case fn := <-uiQueue:
			fn()
		case <-deadline:
			t.Fatal("timed out waiting for the check's result")
		}
	}
}

// drainUI runs whatever UI work is queued now, then waits briefly for more.
func drainUI() {
	for {
		select {
		case fn := <-uiQueue:
			fn()
		case <-time.After(50 * time.Millisecond):
			return
		}
	}
}

func savedConfigWithCleanup(mods []string, key string) Config {
	var c Config
	c.CleanupHotkeyModifiers, c.CleanupHotkeyKey = mods, key
	return c
}

func failCleanup(mods []string, key string) {
	setHotkeyStatus(hotkeyActionCleanup, hotkeyStatus{Mods: mods, Key: key, State: hotkeyFailed, Err: "OSStatus -9878"})
}

func TestSavedCheckClosedWindowLateFailureRecovers(t *testing.T) {
	test.NewTempApp(t)
	owner := test.NewTempWindow(t, nil)
	var open fyne.Window // Settings closed before the answer
	rec := isolateSavedCheck(t, owner, &open, nil)
	mods, key := []string{"Ctrl"}, "Backtick"

	markHotkeyPending(hotkeyActionCleanup)
	startSavedHotkeyCheck([]string{hotkeyActionCleanup}, savedConfigWithCleanup(mods, key), owner,
		savedCheckUI{onSettled: func(f []string) { rec.settled = append(rec.settled, f) }})
	failCleanup(mods, key)
	runUIUntil(t, func() bool { return len(rec.notices) > 0 })
	drainUI()

	if len(rec.notices) != 1 || len(rec.settings) != 1 || rec.settings[0] != hotkeyActionCleanup {
		t.Fatalf("want one notice and Settings opened at Cleanup; notices %q, settings %q", rec.notices, rec.settings)
	}
	if !strings.Contains(rec.notices[0], "Your settings were saved.") || !strings.Contains(rec.notices[0], "Opening Settings") {
		t.Errorf("notice doesn't say it was saved and that Settings is opening: %q", rec.notices[0])
	}
	if strings.Contains(rec.notices[0], "OSStatus") {
		t.Errorf("the notice leads with the raw OS error: %q", rec.notices[0])
	}
	if len(rec.settled) != 0 {
		t.Error("the closed window's own handler ran")
	}
}

func TestSavedCheckClosedWindowLateSuccessIsQuiet(t *testing.T) {
	test.NewTempApp(t)
	owner := test.NewTempWindow(t, nil)
	var open fyne.Window
	rec := isolateSavedCheck(t, owner, &open, nil)
	mods, key := []string{"Ctrl"}, "Backtick"
	markHotkeyPending(hotkeyActionCleanup)
	done := false
	startSavedHotkeyCheck([]string{hotkeyActionCleanup}, savedConfigWithCleanup(mods, key), owner, savedCheckUI{})
	setHotkeyStatus(hotkeyActionCleanup, hotkeyStatus{Mods: mods, Key: key, State: hotkeyOK})
	runUIUntil(t, func() bool { done = savedCheckCancel == nil; return done })
	if len(rec.notices) != 0 || len(rec.settings) != 0 || rec.setup != 0 {
		t.Fatalf("a late success said something: %+v", rec)
	}
}

func TestSavedCheckOpenOwnerHandlesItself(t *testing.T) {
	test.NewTempApp(t)
	owner := test.NewTempWindow(t, nil)
	open := owner
	rec := isolateSavedCheck(t, owner, &open, nil)
	mods, key := []string{"Ctrl"}, "Backtick"
	markHotkeyPending(hotkeyActionCleanup)
	startSavedHotkeyCheck([]string{hotkeyActionCleanup}, savedConfigWithCleanup(mods, key), owner,
		savedCheckUI{onSettled: func(f []string) { rec.settled = append(rec.settled, f) }})
	failCleanup(mods, key)
	runUIUntil(t, func() bool { return len(rec.settled) > 0 })
	if len(rec.notices) != 0 || len(rec.settings) != 0 {
		t.Fatalf("the open window should show it itself, not a notice: %+v", rec)
	}
	if len(rec.settled[0]) != 1 || rec.settled[0][0] != hotkeyActionCleanup {
		t.Fatalf("settled with %q", rec.settled[0])
	}
}

// A newer Save supersedes the older check: the old one never reports, and a
// result for the old chord is not reported as the new one's failure.
func TestSavedCheckNewerSaveSupersedes(t *testing.T) {
	test.NewTempApp(t)
	owner := test.NewTempWindow(t, nil)
	var open fyne.Window
	rec := isolateSavedCheck(t, owner, &open, nil)
	oldMods, oldKey := []string{"Ctrl"}, "Backtick"
	newMods, newKey := []string{"Ctrl", "Shift"}, "Backtick"

	markHotkeyPending(hotkeyActionCleanup)
	startSavedHotkeyCheck([]string{hotkeyActionCleanup}, savedConfigWithCleanup(oldMods, oldKey), owner, savedCheckUI{})
	startSavedHotkeyCheck([]string{hotkeyActionCleanup}, savedConfigWithCleanup(newMods, newKey), owner, savedCheckUI{})

	failCleanup(oldMods, oldKey) // a late answer about the OLD chord
	runUIUntil(t, func() bool { return savedCheckCancel == nil })
	drainUI()
	if len(rec.notices) != 0 || len(rec.settings) != 0 {
		t.Fatalf("a stale result reported a chord that is no longer saved: %+v", rec)
	}

	// The new chord's own failure is reported, once.
	markHotkeyPending(hotkeyActionCleanup)
	startSavedHotkeyCheck([]string{hotkeyActionCleanup}, savedConfigWithCleanup(newMods, newKey), owner, savedCheckUI{})
	failCleanup(newMods, newKey)
	runUIUntil(t, func() bool { return len(rec.notices) > 0 })
	drainUI()
	if len(rec.notices) != 1 || !strings.Contains(rec.notices[0], hotkeyLabel(newMods, newKey)) {
		t.Fatalf("want one notice naming the new chord; got %q", rec.notices)
	}
}

// Another Settings window is open (the user reopened it and may be typing):
// the recovery navigates it rather than building a new one.
func TestSavedCheckNavigatesAlreadyOpenSettings(t *testing.T) {
	test.NewTempApp(t)
	owner := test.NewTempWindow(t, nil)
	other := test.NewTempWindow(t, nil)
	open := other
	rec := isolateSavedCheck(t, owner, &open, nil)
	mods, key := []string{"Ctrl"}, "Backtick"
	markHotkeyPending(hotkeyActionCleanup)
	startSavedHotkeyCheck([]string{hotkeyActionCleanup}, savedConfigWithCleanup(mods, key), owner, savedCheckUI{})
	failCleanup(mods, key)
	runUIUntil(t, func() bool { return len(rec.settings) > 0 })
	if rec.settings[0] != hotkeyActionCleanup {
		t.Fatalf("opened at %q", rec.settings[0])
	}
}

// The real OpenSettingsAtHotkey on an open window: same window, nothing
// rebuilt, so values typed but not saved stay.
func TestOpenSettingsAtHotkeyKeepsTheOpenWindow(t *testing.T) {
	test.NewTempApp(t)
	entry := test.NewTempWindow(t, nil)
	prev := settingsWin
	settingsWin = entry
	t.Cleanup(func() { settingsWin = prev })
	OpenSettingsAtHotkey(hotkeyActionCleanup) // fyne.Do runs inline under the test driver
	if settingsWin != entry {
		t.Fatal("Settings was rebuilt; unsaved values would be lost")
	}
}

func TestSavedCheckUsesSetupWhenOpen(t *testing.T) {
	test.NewTempApp(t)
	owner := test.NewTempWindow(t, nil)
	var open fyne.Window
	setupOpen := true
	rec := isolateSavedCheck(t, owner, &open, &setupOpen)
	mods, key := []string{"Ctrl"}, "Backtick"
	markHotkeyPending(hotkeyActionCleanup)
	startSavedHotkeyCheck([]string{hotkeyActionCleanup}, savedConfigWithCleanup(mods, key), owner, savedCheckUI{})
	failCleanup(mods, key)
	runUIUntil(t, func() bool { return rec.setup > 0 })
	if len(rec.settings) != 0 || len(rec.notices) != 1 || !strings.Contains(rec.notices[0], "Opening the setup") {
		t.Fatalf("want setup's hotkey step and one notice saying so: %+v", rec)
	}
}

// Startup recovery with setup already open on a later step jumps it to the
// hotkey step (not just raising it).
func TestOpenSetupAtHotkeysJumpsAnOpenSetup(t *testing.T) {
	test.NewTempApp(t)
	w := test.NewTempWindow(t, nil)
	prevWin, prevStep := setupWin, setupShowStep
	t.Cleanup(func() { setupWin, setupShowStep = prevWin, prevStep })
	setupWin = w
	got := -1
	setupShowStep = func(i int) { got = i }
	OpenSetupAtHotkeys()
	if got != 0 {
		t.Fatalf("setup went to step %d, want the hotkey step (0)", got)
	}
	if setupWin != w {
		t.Fatal("setup was rebuilt")
	}
}

// ---- wording ----

func TestHotkeyNamesAndPlurals(t *testing.T) {
	one := []string{hotkeyActionCleanup}
	two := []string{hotkeyActionCleanup, hotkeyActionRewrite}
	three := []string{hotkeyActionDictation, hotkeyActionCleanup, hotkeyActionRewrite}
	if s := hotkeySlowNote(one); !strings.Contains(s, "the Cleanup hotkey.") || !strings.Contains(s, "whether it works") {
		t.Errorf("one: %q", s)
	}
	if s := hotkeySlowNote(two); !strings.Contains(s, "the Cleanup and Rewrite hotkeys.") || !strings.Contains(s, "whether they work") {
		t.Errorf("two: %q", s)
	}
	if s := hotkeyWorksNote(three); !strings.Contains(s, ", Cleanup and Rewrite hotkeys work.") || !strings.HasPrefix(s, "The ") {
		t.Errorf("three: %q", s)
	}
	if s := hotkeyWorksNote(one); s != "The Cleanup hotkey works." {
		t.Errorf("one works: %q", s)
	}
}

func TestProblemLeadsWithPlainWordsAndKeepsDetail(t *testing.T) {
	st := hotkeyStatus{Mods: []string{"Ctrl"}, Key: "Backtick", State: hotkeyFailed, Err: "RegisterEventHotKey failed: OSStatus -9878"}
	if strings.Contains(st.problem(), "OSStatus") {
		t.Errorf("problem shows the raw error: %q", st.problem())
	}
	if st.detail() != st.Err {
		t.Errorf("detail lost: %q", st.detail())
	}
	inUse := hotkeyStatus{Mods: []string{"Ctrl"}, Key: "Backtick", State: hotkeyInUse, Err: "already registered"}
	if inUse.detail() != "" {
		t.Error("in use needs no details line")
	}
}

// A red line appearing or going away asks the window to re-measure its
// scroll area (Settings' relayout / setup's), so the line stays reachable.
func TestFieldAsksForRelayoutWhenItsLineChanges(t *testing.T) {
	isolateHotkeys(t, nil)
	f := newTestField(t, hotkeyActionCleanup, []string{"Ctrl"}, "Backtick")
	n := 0
	f.onLayout = func() { n++ }
	failCleanup([]string{"Ctrl"}, "Backtick")
	runUIUntil(t, func() bool { return n > 0 })
	if !f.status.Visible() {
		t.Fatal("the red line isn't shown")
	}
}
