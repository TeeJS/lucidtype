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
	"sync"
	"time"
)

// The three hotkey actions, in display order. The names match hotkeyLoop.name.
const (
	hotkeyActionDictation = "dictation"
	hotkeyActionCleanup   = "cleanup"
	hotkeyActionRewrite   = "rewrite"
)

var hotkeyActions = []string{hotkeyActionDictation, hotkeyActionCleanup, hotkeyActionRewrite}

// hotkeyActionLabel is the action's name as the UI shows it.
func hotkeyActionLabel(action string) string {
	switch action {
	case hotkeyActionDictation:
		return "Dictate"
	case hotkeyActionCleanup:
		return "Cleanup"
	case hotkeyActionRewrite:
		return "Rewrite"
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
func (s hotkeyStatus) problem() string {
	chord := hotkeyLabel(s.Mods, s.Key)
	switch s.State {
	case hotkeyInUse:
		return chord + " is already in use by another program, so it does nothing in LucidType."
	case hotkeyInvalid:
		return chord + " can't be used as a hotkey (" + s.Err + ")."
	case hotkeyFailed:
		return osName + " wouldn't let LucidType use " + chord + " (" + s.Err + ")."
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

// whenHotkeysSettled calls done once none of the given actions is still
// being registered, or after timeout, whichever comes first. done runs on
// a background goroutine.
func whenHotkeysSettled(actions []string, timeout time.Duration, done func()) {
	settled := func() bool {
		for _, a := range actions {
			if getHotkeyStatus(a).State == hotkeyPending {
				return false
			}
		}
		return true
	}
	go func() {
		ch := make(chan struct{}, 1)
		remove := onHotkeyStatus(func() {
			select {
			case ch <- struct{}{}:
			default:
			}
		})
		defer remove()
		deadline := time.After(timeout)
		for !settled() {
			select {
			case <-ch:
			case <-deadline:
				done()
				return
			}
		}
		done()
	}()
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

// hotkeyStartupNotice is the one notice shown when LucidType starts with
// hotkeys that don't work; "" when all work.
func hotkeyStartupNotice() (title, text string) {
	failed := failedHotkeys()
	if len(failed) == 0 {
		return "", ""
	}
	title = "A LucidType hotkey isn't working"
	if len(failed) > 1 {
		title = "Some LucidType hotkeys aren't working"
	}
	for _, a := range failed {
		text += hotkeyActionLabel(a) + ": " + getHotkeyStatus(a).problem() + " "
	}
	text += "To change it, " + trayMenuWhere + " and choose \"Fix the … hotkey…\"."
	return title, text
}
