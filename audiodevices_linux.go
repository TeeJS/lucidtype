//go:build linux

// audiodevices_linux.go: picking the microphone on Linux. Same rules as
// Windows and the Mac: the saved device, else one with the same name, else
// the system default.
package main

import (
	"errors"
	"fmt"
	"log"

	"github.com/TeeJS/lucidtype/internal/mac/audio"
)

func listCaptureDevices() ([]captureDevice, error) {
	devs, err := audio.ListDevices()
	if err != nil {
		return nil, err
	}
	out := make([]captureDevice, 0, len(devs))
	for _, d := range devs {
		out = append(out, captureDevice{ID: d.ID, Name: d.Name})
	}
	return out, nil
}

// linuxMic is the mic a recording will open: what the shared code logs
// (micChoice) plus the sound server's ID to open it by.
type linuxMic struct {
	micChoice
	id string
}

func acquireCaptureDevice(wantID, wantName string) (linuxMic, error) {
	m := linuxMic{micChoice: micChoice{Wanted: wantName}}
	if wantID != "" {
		devs, err := audio.ListDevices()
		if err != nil {
			log.Printf("mic: listing devices failed (%v); using system default", err)
		}
		for _, d := range devs {
			if d.ID == wantID {
				m.id, m.Name, m.MatchedBy = d.ID, d.Name, "id"
				return m, nil
			}
		}
		if want := normalizeMicName(wantName); want != "" {
			for _, d := range devs {
				if normalizeMicName(d.Name) == want {
					m.id, m.Name, m.MatchedBy = d.ID, d.Name, "name"
					log.Printf("mic: saved device ID not found; matched %q by name", d.Name)
					return m, nil
				}
			}
		}
		if err == nil {
			log.Printf("mic: configured device %q not found; using system default", wantName)
		}
		m.Missing = true
	}
	d, err := audio.DefaultDevice()
	if err != nil {
		return m, fmt.Errorf("no microphone found: %w", err)
	}
	m.id, m.Name, m.MatchedBy = d.ID, d.Name, "default"
	return m, nil
}

// The mic level slider is hidden on Linux for now (charter: setting it
// needs PulseAudio calls that aren't built yet), so these only report that.
var errNoVolumeControl = errors.New("LucidType can't change the microphone level on Linux yet")

func applyCaptureVolume(string, int) error  { return errNoVolumeControl }
func readCaptureVolume(string) (int, error) { return 0, errNoVolumeControl }
