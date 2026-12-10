// ui_micpicker.go: the microphone chooser shared by Settings → Audio and the
// setup window: a device dropdown ("System Default" first) plus a live input
// level bar, so the user can see the chosen mic actually hears them.
package main

import (
	"log"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

type micPicker struct {
	combo    *widget.Select
	levelBar *widget.ProgressBar
	ids      []string // parallel to combo.Options; [0] = "" = system default

	meter    *levelMonitor
	tickStop chan struct{}
}

// newMicPicker lists the capture devices and preselects currentID.
func newMicPicker(currentID string) *micPicker {
	p := &micPicker{ids: []string{""}}
	names := []string{"System Default"}
	if devs, err := listCaptureDevices(); err != nil {
		log.Printf("mic picker: could not list microphones: %v", err)
	} else {
		for _, d := range devs {
			label := d.Name
			if label == "" {
				label = d.ID
			}
			names = append(names, label)
			p.ids = append(p.ids, d.ID)
		}
	}
	p.combo = widget.NewSelect(names, nil)
	p.combo.SetSelectedIndex(0)
	for i, id := range p.ids {
		if id == currentID {
			p.combo.SetSelectedIndex(i)
		}
	}
	p.levelBar = widget.NewProgressBar()
	p.levelBar.Max = 100
	p.levelBar.TextFormatter = func() string { return "" } // a meter, not a percentage
	// Re-point a running meter at the newly chosen device, so mics can be
	// compared on the fly. Hooked after the initial selection so it doesn't fire.
	p.combo.OnChanged = func(string) {
		if p.meter != nil {
			p.StopMeter()
			p.StartMeter()
		}
	}
	return p
}

// SelectedID is the device ID to save ("" = system default).
func (p *micPicker) SelectedID() string {
	if i := p.combo.SelectedIndex(); i >= 0 && i < len(p.ids) {
		return p.ids[i]
	}
	return ""
}

// StartMeter captures from the selected device and drives the level bar.
// Not saved anywhere — a momentary test. Fyne thread.
func (p *micPicker) StartMeter() {
	if p.meter != nil {
		return
	}
	p.meter = startLevelMonitor(p.SelectedID())
	p.tickStop = make(chan struct{})
	go func(stop chan struct{}, mon *levelMonitor, bar *widget.ProgressBar) {
		t := time.NewTicker(80 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-stop:
				fyne.Do(func() { bar.SetValue(0) }) // final frame: empty bar
				return
			case <-t.C:
				lvl := float64(mon.Level())
				fyne.Do(func() { bar.SetValue(lvl) })
			}
		}
	}(p.tickStop, p.meter, p.levelBar)
}

// StopMeter releases the microphone. Safe to call when not running.
func (p *micPicker) StopMeter() {
	if p.meter == nil {
		return
	}
	close(p.tickStop)
	p.meter.Stop()
	p.meter = nil
}

// SelectedName is the device's display name to save, or "" for System
// Default (the config keeps the name so a renumbered device can be found).
func (p *micPicker) SelectedName() string {
	if i := p.combo.SelectedIndex(); i > 0 && i < len(p.combo.Options) {
		return p.combo.Options[i]
	}
	return ""
}
