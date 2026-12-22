package main

import (
	"log"
	"time"

	"fyne.io/fyne/v2"
)

// ---- after Save: the check that outlives the Settings window ----
//
// Saving a changed hotkey asks the OS to register it, and the answer can come
// after the user has closed Settings. Closing the window doesn't take the
// saved hotkey back, so a refusal that arrives then still has to reach the
// user, with the way to fix it: one notice, and Settings opened on that
// hotkey's tab (the same recovery as at startup). A late success says nothing.
//
// Only the newest Save's check counts: a newer Save supersedes the older one,
// so an old result can never navigate or report a chord that is no longer
// the saved one.

// The seams the tests replace; the app uses the real ones (set in init:
// OpenSettingsAtHotkey leads back here through the Settings window, which Go
// would refuse as an initialization cycle).
var (
	hotkeyNoticeFn         func(title, text string, isError bool)
	openSettingsAtHotkeyFn func(action string)
	openSetupAtHotkeysFn   func()
	settingsWindowFn       func() fyne.Window
	setupOpenFn            func() bool
)

func init() {
	hotkeyNoticeFn = showTrayNotice
	openSettingsAtHotkeyFn = OpenSettingsAtHotkey
	openSetupAtHotkeysFn = OpenSetupAtHotkeys
	settingsWindowFn = func() fyne.Window { return settingsWin }
	setupOpenFn = func() bool { return setupWin != nil }
}

// Fyne thread only.
var (
	savedCheckGen    int
	savedCheckCancel func()
)

// savedCheckSlowAfter is how long Save waits before saying the OS is slow.
var savedCheckSlowAfter = 3 * time.Second

// savedCheckUI is what the Settings window that saved does with the result
// while it is still open. Both run on the Fyne thread.
type savedCheckUI struct {
	onSlow    func(pending []string)
	onSettled func(failed []string)
}

// startSavedHotkeyCheck follows the hotkeys a Save changed (saved is the
// config that Save wrote) until the OS answers. owner is the Settings window
// that saved: while it is open it shows the result itself (ui); once it is
// closed, a failure is recovered the startup way. Fyne thread.
func startSavedHotkeyCheck(actions []string, saved Config, owner fyne.Window, ui savedCheckUI) {
	savedCheckGen++
	gen := savedCheckGen
	if savedCheckCancel != nil {
		savedCheckCancel() // the older Save's check: superseded
		savedCheckCancel = nil
	}
	current := func() bool { return gen == savedCheckGen }
	ownerOpen := func() bool { return owner != nil && settingsWindowFn() == owner }
	savedCheckCancel = watchHotkeys(actions, savedCheckSlowAfter,
		func() {
			postToUI(func() {
				if !current() || !ownerOpen() {
					return
				}
				if r := reportHotkeys(actions); len(r.pending) > 0 && ui.onSlow != nil {
					ui.onSlow(r.pending)
				}
			})
		},
		func() {
			postToUI(func() {
				if !current() {
					return // a newer Save took over
				}
				savedCheckCancel = nil
				failed := savedFailures(actions, saved)
				if ownerOpen() {
					if ui.onSettled != nil {
						ui.onSettled(failed)
					}
					return
				}
				if len(failed) == 0 {
					log.Print("hotkeys: the saved hotkeys work (Settings was closed)")
					return
				}
				recoverHotkeyFailures(failed, "Your settings were saved. ", setupOpenFn())
			})
		})
}

// savedFailures lists the actions that failed for the chord this Save saved
// (a result for another chord belongs to some other change).
func savedFailures(actions []string, saved Config) []string {
	var out []string
	for _, a := range reportHotkeys(actions).failed {
		mods, key := configChord(saved, a)
		if getHotkeyStatus(a).forChord(mods, key) {
			out = append(out, a)
		}
	}
	return out
}

// configChord is an action's chord in a config.
func configChord(c Config, action string) ([]string, string) {
	switch action {
	case hotkeyActionCleanup:
		return c.CleanupHotkeyModifiers, c.CleanupHotkeyKey
	case hotkeyActionRewrite:
		return c.RewriteHotkeyModifiers, c.RewriteHotkeyKey
	case hotkeyActionPasteLast:
		return c.PasteLastHotkeyModifiers, c.PasteLastHotkeyKey
	}
	return c.HotkeyModifiers, c.HotkeyKey
}

// recoverHotkeyFailures is the one recovery for hotkeys that don't work: a
// notice saying so, then the place to fix them, opened for the user. Setup
// when it is the place (open, or not finished at startup), else Settings on
// the first failed hotkey's tab. A window that is already open is navigated,
// not rebuilt, so values typed into it but not saved stay. Fyne thread.
func recoverHotkeyFailures(failed []string, lead string, useSetup bool) {
	if len(failed) == 0 {
		return
	}
	// The setup has no "paste last" line, so that one alone goes to Settings.
	if useSetup && failed[0] != hotkeyActionPasteLast {
		title, text := hotkeyFailureNotice(failed, lead, "the setup")
		hotkeyNoticeFn(title, text, true)
		openSetupAtHotkeysFn()
		return
	}
	title, text := hotkeyFailureNotice(failed, lead, "Settings")
	hotkeyNoticeFn(title, text, true)
	openSettingsAtHotkeyFn(failed[0])
}
