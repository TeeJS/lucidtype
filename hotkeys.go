// hotkeys.go: starts the three hotkey loops and re-registers a hotkey live
// when its chord changes (setup window or Settings), so no restart is needed.
//
// Each loop (registerHotkey / registerCleanupHotkey / registerRewriteHotkey in
// main.go) serves one chord. To change a chord we close that loop's stop
// channel; the loop unregisters its chord and closes its done channel; then a
// new loop registers the new chord. Waiting for done first matters when two
// chords are swapped: the old registration must be gone before the new one.
package main

import (
	"log"
	"sync"
	"time"
)

type hotkeyLoop struct {
	name string
	run  func(stop <-chan struct{}, done chan<- struct{})
	// chord picks this loop's chord out of a config, to spot changes.
	chord func(c Config) string

	stop chan struct{}
	done chan struct{}
}

var (
	hotkeysMu   sync.Mutex
	hotkeyLoops = []*hotkeyLoop{
		{name: "dictation", run: registerHotkey,
			chord: func(c Config) string { return HotkeyDisplay(c.HotkeyModifiers, c.HotkeyKey) }},
		{name: "cleanup", run: registerCleanupHotkey,
			chord: func(c Config) string { return HotkeyDisplay(c.CleanupHotkeyModifiers, c.CleanupHotkeyKey) }},
		{name: "rewrite", run: registerRewriteHotkey,
			chord: func(c Config) string { return HotkeyDisplay(c.RewriteHotkeyModifiers, c.RewriteHotkeyKey) }},
	}
)

// startHotkeys starts all three loops. Called once at startup.
func startHotkeys() {
	hotkeysMu.Lock()
	defer hotkeysMu.Unlock()
	for _, l := range hotkeyLoops {
		l.start()
	}
}

// reregisterChangedHotkeys restarts the loops whose chord differs between
// old and next. All changed loops are stopped before any is restarted.
func reregisterChangedHotkeys(old, next Config) {
	hotkeyOp(func() { doReregisterChangedHotkeys(old, next) })
}

// hotkeyOp runs a register/unregister job. On Windows: right here. On macOS
// ((un)registering runs on Fyne's thread, which the caller, a button or
// Save, is usually holding) jobs go to one background worker, in order, so
// the window never stalls and "pause" can't overtake "resume".
func hotkeyOp(job func()) {
	if !reregisterOffUIThread {
		job()
		return
	}
	hotkeyJobsOnce.Do(func() {
		hotkeyJobs = make(chan func(), 16)
		go func() {
			for j := range hotkeyJobs {
				j()
			}
		}()
	})
	hotkeyJobs <- job
}

var (
	hotkeyJobsOnce sync.Once
	hotkeyJobs     chan func()
)

func doReregisterChangedHotkeys(old, next Config) {
	hotkeysMu.Lock()
	defer hotkeysMu.Unlock()
	if hotkeysSuspended > 0 {
		return // resumeHotkeys registers from the (new) current config
	}
	var changed []*hotkeyLoop
	for _, l := range hotkeyLoops {
		if l.stop != nil && l.chord(old) != l.chord(next) {
			changed = append(changed, l)
		}
	}
	for _, l := range changed {
		l.halt()
	}
	for _, l := range changed {
		log.Printf("%s hotkey: re-registering as %s", l.name, l.chord(next))
		l.start()
	}
}

func (l *hotkeyLoop) start() {
	l.stop, l.done = make(chan struct{}), make(chan struct{})
	go l.run(l.stop, l.done)
}

// halt stops the loop and waits (up to 2 s) for its chord to be unregistered.
// A loop in the middle of a press finishes that press first.
func (l *hotkeyLoop) halt() {
	close(l.stop)
	select {
	case <-l.done:
	case <-time.After(2 * time.Second):
		log.Printf("%s hotkey: old loop still busy; registering the new chord anyway", l.name)
	}
}

// waitPressOrStop waits for the chord's next press. If stop is closed first,
// it unregisters the chord and returns false (the loop should return).
func waitPressOrStop(hk *platformHotkey, stop <-chan struct{}) bool {
	select {
	case <-hk.Keydown():
		return true
	case <-stop:
		if err := unregisterPlatformHotkey(hk); err != nil {
			log.Printf("hotkey unregister: %v", err)
		}
		return false
	}
}

// hotkeysSuspended counts open "listening" hotkey fields (ui_hotkeyfield.go).
var hotkeysSuspended int

// suspendHotkeys unregisters all three chords so a hotkey field can hear
// them as ordinary key presses. Pair every call with resumeHotkeys.
func suspendHotkeys() { hotkeyOp(doSuspendHotkeys) }

func doSuspendHotkeys() {
	hotkeysMu.Lock()
	defer hotkeysMu.Unlock()
	hotkeysSuspended++
	if hotkeysSuspended > 1 {
		return
	}
	for _, l := range hotkeyLoops {
		if l.stop != nil {
			l.halt()
			l.stop = nil
		}
	}
	log.Print("hotkeys: paused while a hotkey is being recorded")
}

// resumeHotkeys re-registers the chords from the current config.
func resumeHotkeys() { hotkeyOp(doResumeHotkeys) }

func doResumeHotkeys() {
	hotkeysMu.Lock()
	defer hotkeysMu.Unlock()
	if hotkeysSuspended == 0 {
		return
	}
	hotkeysSuspended--
	if hotkeysSuspended > 0 {
		return
	}
	for _, l := range hotkeyLoops {
		l.start()
	}
	log.Print("hotkeys: resumed")
}
