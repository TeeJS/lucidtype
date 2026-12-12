package main

// ui_settingslocation.go: the "where are my settings kept" choice (Windows
// portable copies only; see paths_installed.go for the rule). It shows up
// in three places, all built here:
//
//   - a one-time question when an older portable copy first runs 0.4.1
//     (askSettingsLocation),
//   - a row in the first-run setup's Welcome step,
//   - a group in Settings > General.
//
// Everywhere else (an installed copy, the Mac, Linux) newSettingsLocationUI
// returns nil and nothing is shown.

import (
	"log"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

const (
	settingsLocProfileLabel = "In my user profile (recommended)"
	settingsLocExeLabel     = "In LucidType's own folder (portable)"
	settingsLocProfileNote  = "Every copy of LucidType on this PC shares them, and they stay when you replace lucidtype.exe with a newer one."
	settingsLocExeNote      = "They sit next to lucidtype.exe and travel with the folder, for example on a USB stick."
)

// chooseSettingsLocation records the choice and saves the running settings
// to the chosen place, so nothing is lost and no setup is repeated.
func chooseSettingsLocation(loc string) error {
	if err := setSettingsLocation(loc); err != nil {
		return err
	}
	configWriteMu.Lock()
	defer configWriteMu.Unlock()
	return currentConfig().Save()
}

// settingsLocationUI is the two-way choice as a radio group plus a line
// saying what the selected choice means.
type settingsLocationUI struct {
	radio *widget.RadioGroup
	where *widget.Label
}

// newSettingsLocationUI returns nil when this copy has no choice to offer.
func newSettingsLocationUI() *settingsLocationUI {
	if !settingsLocationChoosable() {
		return nil
	}
	u := &settingsLocationUI{where: hint("")}
	u.radio = widget.NewRadioGroup([]string{settingsLocProfileLabel, settingsLocExeLabel}, func(s string) {
		note := settingsLocProfileNote
		if s == settingsLocExeLabel {
			note = settingsLocExeNote
		}
		u.where.SetText(wrapText(note, hintWidth))
	})
	u.radio.Required = true
	// Shows where the settings ARE, also while the one-time question is
	// unanswered, so saving something unrelated never moves them.
	if settingsLocation() == settingsInExeFolder {
		u.radio.SetSelected(settingsLocExeLabel)
	} else {
		u.radio.SetSelected(settingsLocProfileLabel)
	}
	return u
}

func (u *settingsLocationUI) objects() []fyne.CanvasObject {
	if u == nil {
		return nil
	}
	return []fyne.CanvasObject{u.radio, u.where}
}

func (u *settingsLocationUI) selected() string {
	if u.radio.Selected == settingsLocExeLabel {
		return settingsInExeFolder
	}
	return settingsInProfile
}

// changed reports whether the user picked the other place.
func (u *settingsLocationUI) changed() bool {
	return u != nil && u.selected() != settingsLocation()
}

// apply records a changed choice. It does not save the settings: the
// caller's own save, right after, lands in the new place. undo puts the
// earlier place back if that save fails (a no-op when nothing changed).
func (u *settingsLocationUI) apply() (undo func(), err error) {
	undo = func() {}
	if !u.changed() {
		return undo, nil
	}
	old := settingsLocation()
	if err := setSettingsLocation(u.selected()); err != nil {
		return undo, err
	}
	return func() {
		if rerr := setSettingsLocation(old); rerr != nil {
			log.Printf("settings: couldn't go back to %q: %v", old, rerr)
		}
	}, nil
}

// askSettingsLocation puts the one-time question to the user of an older
// portable copy. then runs once, after an answer or after the window is
// closed without one (the question then comes back at the next start).
// Fyne thread.
func askSettingsLocation(then func()) {
	w := fyneApp.NewWindow("LucidType: where to keep your settings")
	done := false
	finish := func() {
		if !done {
			done = true
			then()
		}
	}
	errLabel := widget.NewLabel("")
	errLabel.Importance = widget.DangerImportance
	errLabel.Hide()
	pick := func(loc string) {
		if err := chooseSettingsLocation(loc); err != nil {
			log.Printf("settings: choosing %q failed: %v", loc, err)
			errLabel.SetText(wrapText(err.Error(), hintWidth))
			errLabel.Show()
			return
		}
		w.Close()
	}
	profileBtn := widget.NewButton(settingsLocProfileLabel, func() { pick(settingsInProfile) })
	profileBtn.Importance = widget.HighImportance
	exeBtn := widget.NewButton(settingsLocExeLabel, func() { pick(settingsInExeFolder) })
	w.SetContent(container.NewPadded(container.NewVBox(
		widget.NewLabelWithStyle("Where should LucidType keep its settings?", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		hint("New in this version: you choose. Your current settings are kept either way, and you can change this later in Settings, on the General tab."),
		widget.NewSeparator(),
		profileBtn,
		hint(settingsLocProfileNote),
		widget.NewSeparator(),
		exeBtn,
		hint(settingsLocExeNote+" This is how LucidType worked until now."),
		errLabel,
	)))
	w.SetOnClosed(finish)
	w.CenterOnScreen()
	w.Show()
	raiseWindow(w)
}

// settingsLocationSetupSteps is the setup's own page for the choice: one
// step for a Windows portable copy, none anywhere else.
func settingsLocationSetupSteps() []setupStep {
	u := newSettingsLocationUI()
	if u == nil {
		return nil
	}
	return []setupStep{{
		title: "Where to keep your settings",
		body: container.NewVBox(
			hint("LucidType saves your hotkeys and other settings in one small file. Choose where it goes:"),
			u.radio,
			u.where,
			hint("Not sure? Choose the first one. You can change this later in Settings, on the General tab, under Keep settings."),
		),
		onLeave: func(*Config) error {
			// Record the choice and bring along what is saved so far, so
			// every later save in this setup lands in the chosen place.
			if u.changed() {
				return chooseSettingsLocation(u.selected())
			}
			return nil
		},
	}}
}
