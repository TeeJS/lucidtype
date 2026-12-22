// hotkeystatus.go: what actually happened when each hotkey was registered.
//
// Before this, a hotkey that Windows refused (another program already had
// the chord) only left a line in the log. LucidType then looked fine, and
// pressing the keys did nothing. Now each of the three hotkey loops records
// its real result here, and the UI shows it:
//   - under the hotkey's own Change button (Settings and setup),
//   - in the setup's "Try it" step, which won't tell you to press a hotkey
//     that isn't working,
//   - as a "Fix the … hotkey…" line at the top of the tray menu, plus one
//     notice when LucidType starts.
//
// Only the registration itself is recorded. Pausing the hotkeys while a
// Change button is listening is not a failure and doesn't touch this.
package main

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// The three hotkey actions, in display order. The names match hotkeyLoop.name.
const (
	hotkeyActionDictation = "dictation"
	hotkeyActionCleanup   = "cleanup"
	hotkeyActionRewrite   = "rewrite"
	hotkeyActionPasteLast = "pastelast"
)

var hotkeyActions = []string{hotkeyActionDictation, hotkeyActionCleanup, hotkeyActionRewrite, hotkeyActionPasteLast}

// hotkeyActionLabel is the action's name as the UI shows it.
func hotkeyActionLabel(action string) string {
	switch action {
	case hotkeyActionDictation:
		return "Dictate"
	case hotkeyActionCleanup:
		return "Cleanup"
	case hotkeyActionRewrite:
		return "Rewrite"
	case hotkeyActionPasteLast:
		return "Paste last"
	}
	return action
}

// Registration outcomes.
const (
	hotkeyPending = "pending" // being registered right now
	hotkeyOK      = "ok"      // registered: pressing it works
	hotkeyInUse   = "in-use"  // the OS says the chord is already taken
	hotkeyInvalid = "invalid" // the saved chord can't be a hotkey (bad config)
	hotkeyFailed  = "failed"  // any other registration error
)

// hotkeyStatus is one action's latest registration result.
type hotkeyStatus struct {
	Mods  []string // the chord it was for, in config form
	Key   string
	State string // one of the outcomes above
	Err   string // the error text, for the failure states
}

// failed reports whether the hotkey is known not to work.
func (s hotkeyStatus) failed() bool {
	return s.State == hotkeyInUse || s.State == hotkeyInvalid || s.State == hotkeyFailed
}

// forChord reports whether this status is about the given chord (a hotkey
// field showing a different, not-yet-saved chord shouldn't show it).
func (s hotkeyStatus) forChord(mods []string, key string) bool {
	return HotkeyDisplay(s.Mods, s.Key) == HotkeyDisplay(mods, key)
}

// problem is the plain-language reason a failed hotkey doesn't work, or "".
// It leads with what the user can understand; the OS's own wording is in
// detail (and the log), never the whole message.
func (s hotkeyStatus) problem() string {
	chord := hotkeyLabel(s.Mods, s.Key)
	switch s.State {
	case hotkeyInUse:
		return chord + " is already in use by another program, so it does nothing in LucidType."
	case hotkeyInvalid:
		return chord + " can't be used as a hotkey."
	case hotkeyFailed:
		if s.unboundByDesktop() {
			return desktopName + " hasn't set a key for this hotkey yet, so it does nothing."
		}
		return osName + " wouldn't let LucidType use " + chord + "."
	}
	return ""
}

// unboundByDesktop: Linux only. The hotkey is registered, but the desktop
// has no key set for it.
func (s hotkeyStatus) unboundByDesktop() bool {
	return hotkeysOwnedByDesktop && s.State == hotkeyFailed && s.Err == desktopNoKeyText
}

// detail is the raw error behind problem, for a "Details:" line; "" when
// there is none, or when problem already says it all (in use).
func (s hotkeyStatus) detail() string {
	if s.unboundByDesktop() {
		return ""
	}
	if s.State == hotkeyInvalid || s.State == hotkeyFailed {
		return s.Err
	}
	return ""
}

var (
	hotkeyStatusMu        sync.Mutex
	hotkeyStatuses        = map[string]hotkeyStatus{}
	hotkeyStatusListeners = map[int]func(){}
	hotkeyStatusNextID    int
)

// setHotkeyStatus records one action's result and tells the listeners.
// Any goroutine.
func setHotkeyStatus(action string, s hotkeyStatus) {
	hotkeyStatusMu.Lock()
	s.Mods = append([]string{}, s.Mods...)
	hotkeyStatuses[action] = s
	var fns []func()
	for _, fn := range hotkeyStatusListeners {
		fns = append(fns, fn)
	}
	hotkeyStatusMu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

// markHotkeyPending records that an action's hotkey is about to be
// registered, keeping the chord it last had.
func markHotkeyPending(action string) {
	st := getHotkeyStatus(action)
	st.State, st.Err = hotkeyPending, ""
	setHotkeyStatus(action, st)
}

// getHotkeyStatus returns one action's latest result (State "" = not tried yet).
func getHotkeyStatus(action string) hotkeyStatus {
	hotkeyStatusMu.Lock()
	defer hotkeyStatusMu.Unlock()
	return hotkeyStatuses[action]
}

// failedHotkeys lists the actions whose hotkey is known not to work, in
// display order.
func failedHotkeys() []string {
	var out []string
	for _, a := range hotkeyActions {
		if getHotkeyStatus(a).failed() {
			out = append(out, a)
		}
	}
	return out
}

// onHotkeyStatus calls fn (on the calling goroutine of setHotkeyStatus) after
// every change. The returned func removes it. UI listeners wrap their work
// in fyne.Do.
func onHotkeyStatus(fn func()) (remove func()) {
	hotkeyStatusMu.Lock()
	id := hotkeyStatusNextID
	hotkeyStatusNextID++
	hotkeyStatusListeners[id] = fn
	hotkeyStatusMu.Unlock()
	return func() {
		hotkeyStatusMu.Lock()
		delete(hotkeyStatusListeners, id)
		hotkeyStatusMu.Unlock()
	}
}

// watchHotkeys waits for the given actions' registration results.
// onSettled runs once, when none of them is still being registered, however
// long that takes: a late result is a result, never a guessed success.
// onSlow (optional) runs once if they are still pending after slowAfter.
// Both run on a background goroutine. cancel stops the watch; after it
// returns, neither runs.
func watchHotkeys(actions []string, slowAfter time.Duration, onSlow, onSettled func()) (cancel func()) {
	pendingNow := func() bool {
		for _, a := range actions {
			if getHotkeyStatus(a).State == hotkeyPending {
				return true
			}
		}
		return false
	}
	changed := make(chan struct{}, 1)
	stop := make(chan struct{})
	finished := make(chan struct{})
	remove := onHotkeyStatus(func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	go func() {
		defer close(finished)
		defer remove()
		var slow <-chan time.Time
		if onSlow != nil {
			t := time.NewTimer(slowAfter)
			defer t.Stop()
			slow = t.C
		}
		for pendingNow() {
			select {
			case <-changed:
			case <-slow:
				slow = nil
				onSlow()
			case <-stop:
				return
			}
		}
		select {
		case <-stop:
		default:
			onSettled()
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() { close(stop) })
		<-finished
	}
}

// hotkeyReport sorts actions by their current result.
type hotkeyReport struct {
	failed  []string // known not to work
	pending []string // result not known yet
}

func reportHotkeys(actions []string) hotkeyReport {
	var r hotkeyReport
	for _, a := range actions {
		switch st := getHotkeyStatus(a); {
		case st.failed():
			r.failed = append(r.failed, a)
		case st.State == hotkeyPending:
			r.pending = append(r.pending, a)
		}
	}
	return r
}

// changedHotkeyActions lists the actions whose chord differs between two
// configs: the ones a save re-registers.
func changedHotkeyActions(old, next Config) []string {
	var out []string
	for _, l := range hotkeyLoops {
		if l.chord(old) != l.chord(next) {
			out = append(out, l.name)
		}
	}
	return out
}

// hotkeyFixLabel is the tray menu line for a failed hotkey.
func hotkeyFixLabel(action string) string {
	s := getHotkeyStatus(action)
	return fmt.Sprintf("Fix the %s hotkey (%s isn't working)…", hotkeyActionLabel(action), hotkeyLabel(s.Mods, s.Key))
}

// hotkeyNames is "the Cleanup hotkey" / "the Cleanup and Rewrite hotkeys" /
// "the Dictation, Cleanup and Rewrite hotkeys", and whether that is plural.
func hotkeyNames(actions []string) (string, bool) {
	var names []string
	for _, a := range actions {
		names = append(names, hotkeyActionLabel(a))
	}
	switch len(names) {
	case 0:
		return "the hotkeys", true
	case 1:
		return "the " + names[0] + " hotkey", false
	}
	return "the " + strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1] + " hotkeys", true
}

// hotkeySlowNote says that Save is still waiting for the OS's answer.
func hotkeySlowNote(pending []string) string {
	names, plural := hotkeyNames(pending)
	whether := "whether it works"
	if plural {
		whether = "whether they work"
	}
	return "Saved. Still waiting for " + osName + " to confirm " + names +
		". This window will say " + whether + " as soon as it knows."
}

// hotkeyWorksNote confirms the changed hotkeys work.
func hotkeyWorksNote(actions []string) string {
	names, plural := hotkeyNames(actions)
	if plural {
		return "T" + names[1:] + " work."
	}
	return "T" + names[1:] + " works."
}

// hotkeyStartupNotice is the one notice shown when LucidType starts with
// hotkeys that don't work; "" when all work. opening says what LucidType is
// opening for the user right now (Settings on that hotkey, or the setup).
func hotkeyStartupNotice(opening string) (title, text string) {
	return hotkeyFailureNotice(failedHotkeys(), "", opening)
}

// hotkeyFailureNotice is the one notice for hotkeys that don't work: lead
// (may be ""), each one's plain reason, and what LucidType is opening now.
// The OS's raw error is left to the log and the red line in the window.
func hotkeyFailureNotice(failed []string, lead, opening string) (title, text string) {
	if len(failed) == 0 {
		return "", ""
	}
	title = "A LucidType hotkey isn't working"
	if len(failed) > 1 {
		title = "Some LucidType hotkeys aren't working"
	}
	text = lead
	for _, a := range failed {
		text += hotkeyActionLabel(a) + ": " + getHotkeyStatus(a).problem() + " "
	}
	text += "Opening " + opening + " so you can pick a different one."
	return title, text
}
