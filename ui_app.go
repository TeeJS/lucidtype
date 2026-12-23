// ui_app.go: the Fyne application — tray icon + menu, theme, and the
// recording indicators. Portable: no Win32 here; OS-specific bits go through
// the seams in platform_<os>.go (see platform_windows.go for the list).
//
// How Fyne fits with the rest of LucidType:
//   - Fyne owns the MAIN goroutine (a.Run in runUI blocks there until Quit).
//     Its windows, and every change to a widget, must happen on Fyne's own
//     thread. From any other goroutine (hotkey loops, the transcriber, a
//     network call finishing) we hand work over with fyne.Do (fire and forget)
//     or fyne.DoAndWait (wait for it to run).
//   - The global hotkeys (golang.design/x/hotkey) run their own message loops
//     on their own goroutines, side by side with Fyne's loop — proven in the
//     Fyne spike (branch spike/fyne).
//   - The tray is Fyne's own (desktop.App), which uses the fyne.io/systray
//     library under the hood. It replaced getlantern/systray.
package main

import (
	_ "embed"
	"image/color"
	"log"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/systray"
)

// Tray icons, embedded at compile time. PNG rather than .ico because Fyne
// converts whatever we give it to each OS's icon format, and Go can decode
// PNG everywhere (it has no .ico decoder). The idle icon (purple L) shows when
// waiting; the recording icon (red L) replaces it while a dictation is
// recording, but only when Settings → Audio → "Change tray-icon color while
// recording" (NotifyColorChange) is on.

//go:embed icon.png
var iconIdlePNG []byte

//go:embed icon_recording.png
var iconRecordingPNG []byte

var (
	trayIconIdle      = fyne.NewStaticResource("icon.png", iconIdlePNG)
	trayIconRecording = fyne.NewStaticResource("icon_recording.png", iconRecordingPNG)
)

// fyneApp is the one Fyne application. Set once in runUI before anything can
// open a window.
var fyneApp fyne.App

// colorNameDiffRed is our one custom theme colour: the review window's
// "changed word" red. Everything else comes from Fyne's default theme, which
// follows the system's light/dark setting by itself (T.J.'s decision).
const colorNameDiffRed fyne.ThemeColorName = "lucidDiffRed"

// lucidTheme is Fyne's default theme plus the diff red. Embedding the default
// theme means every other colour, font and size is inherited unchanged.
type lucidTheme struct{ fyne.Theme }

// Color returns RGB(220,0,0) for the diff red — the value field-tested on the
// old review window (CSS "darkred", 139,0,0, was too close to black to spot)
// — and defers to the default theme for everything else, in both light and
// dark mode.
func (t lucidTheme) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	if n == colorNameDiffRed {
		return color.NRGBA{R: 220, A: 255}
	}
	return t.Theme.Color(n, v)
}

// runUI creates the Fyne app, the tray icon and menu, starts the hotkey
// loops, and then runs Fyne's event loop. It blocks until the user picks
// Quit, so it must be called last, from main().
func runUI() {
	a := app.NewWithID("com.teejs.lucidtype")
	fyneApp = a
	a.Settings().SetTheme(lucidTheme{theme.DefaultTheme()})
	a.SetIcon(trayIconIdle) // also the icon in each window's title bar

	desk, ok := a.(desktop.App)
	if !ok {
		// Every desktop OS Fyne supports has a tray; this would only happen
		// on a mobile build, which LucidType isn't.
		log.Print("ui: this platform has no system tray; Settings is unreachable")
	} else {
		// Menu items, in display order: version, Settings, setup, Quit.
		// Fyne recognises the "Quit" label as its quit item, so it doesn't
		// add a second one of its own.
		// The first line shows the version (T.J., 2026-12-09); it does
		// nothing when clicked, so it's disabled (drawn greyed).
		versionItem := fyne.NewMenuItem(versionLabel(), nil)
		versionItem.Disabled = true
		trayModeItem = fyne.NewMenuItem("Dictation mode", nil)
		trayModeItem.ChildMenu = fyne.NewMenu("")
		// Shown only in the Hands-free modes (refreshTrayModeMenu): puts a
		// dragged recording bar back at the bottom centre (T.J. #718).
		trayResetBarItem = fyne.NewMenuItem("Reset recording bar position", resetPillPosition)
		trayMenuItems = []*fyne.MenuItem{
			versionItem,
			fyne.NewMenuItemSeparator(),
			trayModeItem,
			trayResetBarItem,
			fyne.NewMenuItem("Copy last", func() { go copyLast() }),
			fyne.NewMenuItem("History…", openHistory),
			fyne.NewMenuItem("Settings…", OpenSettings),
			fyne.NewMenuItem("Run setup again…", OpenSetup),
			fyne.NewMenuItemSeparator(),
			fyne.NewMenuItem("Quit", a.Quit),
		}
		trayMenu = fyne.NewMenu("LucidType", trayMenuItems...)
		refreshTrayModeMenu()
		// A hotkey that doesn't work gets a "Fix the … hotkey…" line at the
		// top of this menu, for as long as it doesn't work.
		onHotkeyStatus(func() { fyne.Do(refreshTrayModeMenu) })
		desk.SetSystemTrayMenu(trayMenu)
		desk.SetSystemTrayIcon(trayIconIdle)
	}

	a.Lifecycle().SetOnStarted(func() {
		systray.SetTooltip("LucidType (idle)")

		// Each hotkey runs its own event loop on its own goroutine, so they
		// work concurrently with the tray and the windows.
		startHotkeys()
		// Once the three have been tried (however long that takes), a
		// hotkey that doesn't work gets one notice, and LucidType opens the
		// place to fix it: Settings on that hotkey's tab, or the setup if
		// it is still to be finished (its hotkey step shows the problem).
		watchHotkeys(hotkeyActions, 0, nil, func() {
			fyne.Do(recoverFailedHotkeysAtStartup)
		})

		// First run (or a setup that was closed before finishing): open the
		// setup window, which walks through server, AI and a test.
		// An older portable copy (Windows) is first asked, once, where its
		// settings should live; the setup, if due, follows that answer.
		openSetupIfPending := func() {
			if currentConfig().SetupPending {
				OpenSetup()
			}
		}
		if settingsLocationPending() {
			fyne.Do(func() { askSettingsLocation(openSetupIfPending) })
		} else {
			openSetupIfPending()
		}
	})

	a.Run()
	log.Print("lucidtype exiting")
}

// setTrayRecording swaps the tray icon and tooltip between idle and
// recording. Safe to call from any goroutine: the change is handed to the
// Fyne thread.
func setTrayRecording(recording bool) {
	if fyneApp == nil {
		return
	}
	desk, ok := fyneApp.(desktop.App)
	if !ok {
		return
	}
	icon, tip := trayIconIdle, "LucidType (idle)"
	if recording {
		icon, tip = trayIconRecording, "LucidType (recording…)"
	}
	fyne.Do(func() {
		desk.SetSystemTrayIcon(icon)
		systray.SetTooltip(tip)
	})
}

// Frequencies in Hz and durations in ms for the start/stop chimes.
// 800 → 400 is a comfortable interval; 120 ms is short enough to not feel
// laggy when push-to-talking quickly.
const (
	beepStartFreqHz uint32 = 800
	beepStopFreqHz  uint32 = 400
	beepDurationMs  uint32 = 120
)

// startRecordingIndicator is called right after a real hotkey-DOWN. Both
// effects are best-effort (indicators are non-essential UX) and both are
// gated by settings: NotifyColorChange (tray icon) and NotifyBeep (chime).
func startRecordingIndicator() {
	cfg := currentConfig()
	if cfg.NotifyColorChange {
		setTrayRecording(true)
	}
	if cfg.NotifyBeep {
		beep(beepStartFreqHz, beepDurationMs)
	}
	if cfg.MuteWhileRecording {
		muteSound() // after the beep, so the beep is heard
	}
}

// stopRecordingIndicator is called when recording stops. It must always put
// the idle icon back if the colour setting is on, even if the recording
// errored, so the user isn't left looking at a stuck red icon.
func stopRecordingIndicator() {
	cfg := currentConfig()
	unmuteSound() // before the beep; does nothing unless LucidType muted
	if cfg.NotifyColorChange {
		setTrayRecording(false)
	}
	if cfg.NotifyBeep {
		beep(beepStopFreqHz, beepDurationMs)
	}
}

// The tray menu and its "Dictation mode" submenu, kept so the submenu's
// tick can follow the setting (a change in Settings, or a pick here).
var (
	trayMenu         *fyne.Menu
	trayModeItem     *fyne.MenuItem
	trayResetBarItem *fyne.MenuItem
	trayMenuItems    []*fyne.MenuItem // the full menu; Reset is left out when it doesn't apply
)

// refreshTrayModeMenu rebuilds the "Dictation mode" submenu with a tick on
// the current mode. Fyne thread.
func refreshTrayModeMenu() {
	if trayModeItem == nil {
		return
	}
	mode := currentConfig().DictationMode
	var items []*fyne.MenuItem
	for _, m := range dictationModes {
		m := m
		it := fyne.NewMenuItem(m.Label, func() { setDictationModeFromTray(m.Key) })
		it.Checked = m.Key == mode
		items = append(items, it)
	}
	trayModeItem.ChildMenu.Items = items
	if trayMenu != nil {
		handsFree := mode == dictationModePill || mode == dictationModePillPolished
		var top []*fyne.MenuItem
		for i, it := range trayMenuItems {
			if it == trayResetBarItem && !handsFree {
				continue
			}
			top = append(top, it)
			if i == 0 { // right under the version line
				top = append(top, hotkeyFixMenuItems()...)
			}
		}
		trayMenu.Items = top
		trayMenu.Refresh()
	}
}

// recoverFailedHotkeysAtStartup takes the user straight to the hotkey
// that doesn't work. Fyne thread.
func recoverFailedHotkeysAtStartup() {
	tellConfigProblem() // an unreadable settings file: said once, here, when the tray can show it
	recoverHotkeyFailures(failedHotkeys(), "", setupWin != nil || currentConfig().SetupPending)
}

// hotkeyFixMenuItems are the tray lines for hotkeys that don't work, each
// opening Settings on that hotkey's tab; none when all work.
func hotkeyFixMenuItems() []*fyne.MenuItem {
	var out []*fyne.MenuItem
	for _, a := range failedHotkeys() {
		a := a
		out = append(out, fyne.NewMenuItem(hotkeyFixLabel(a), func() { OpenSettingsAtHotkey(a) }))
	}
	return out
}

// setDictationModeFromTray switches the dictation mode, saves it to
// config.json, and applies it from the next press of the hotkey.
func setDictationModeFromTray(mode string) {
	configWriteMu.Lock()
	defer configWriteMu.Unlock()
	next := currentConfig()
	if next.DictationMode == mode {
		return
	}
	next.DictationMode = mode
	next.DictateInWindow = mode == dictationModeWindow
	if err := next.Save(); err != nil {
		log.Printf("tray: saving dictation mode: %v", err)
	}
	applyConfigChange(next)
}

// trayModeChanged moves the submenu's tick after the mode changes. Safe
// from any goroutine.
func trayModeChanged() {
	if fyneApp != nil {
		fyne.Do(refreshTrayModeMenu)
	}
}
