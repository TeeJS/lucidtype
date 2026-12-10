//go:build darwin

// audiodevices_darwin.go: the macOS microphone list, lookup, input level and
// permission check. The IDs are CoreAudio device UIDs (stable across reboots
// and replugging); that's what config.json's mic_device_id stores on a Mac.
package main

import (
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/TeeJS/lucidtype/internal/mac/audio"
)

// listCaptureDevices returns the connected microphones.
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

// macMic is the mic a recording will open: what the shared code logs
// (micChoice) plus the CoreAudio ID to open it by.
type macMic struct {
	micChoice
	id string
}

// acquireCaptureDevice picks the mic to record from: the saved ID, else a
// mic with the same name (IDs can change, e.g. a different USB port on some
// adapters), else the system default. Same rules as the Windows version.
func acquireCaptureDevice(wantID, wantName string) (macMic, error) {
	m := macMic{micChoice: micChoice{Wanted: wantName}}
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

// applyCaptureVolume sets the mic's input level (0–100%) now: the same
// control as the Input slider in System Settings → Sound.
func applyCaptureVolume(deviceID string, pct int) error {
	return audio.SetInputVolume(deviceID, pct)
}

// readCaptureVolume returns the mic's current input level as 0–100%.
func readCaptureVolume(deviceID string) (int, error) { return audio.InputVolume(deviceID) }

var (
	micNoticeMu   sync.Mutex
	micNoticeLast time.Time
)

// ensureMicPermission returns nil if LucidType may record. The first time,
// macOS asks the user (its own dialog; we wait for the answer). If they
// said no earlier, we explain why there's no text and open the Microphone
// settings page, at most once a minute so a held hotkey doesn't flood.
func ensureMicPermission() error {
	switch audio.MicAuthorization() {
	case audio.Authorized:
		return nil
	case audio.NotDetermined:
		if audio.RequestMicAccess() {
			return nil
		}
	}
	micNoticeMu.Lock()
	show := time.Since(micNoticeLast) > time.Minute
	if show {
		micNoticeLast = time.Now()
	}
	micNoticeMu.Unlock()
	if show {
		log.Printf("mic: permission not granted (%s); opening System Settings", audio.MicAuthorization())
		go showTrayNotice("LucidType can't hear you yet",
			"Turn LucidType on in System Settings → Privacy & Security → Microphone (opening it now), then try again.", true)
		audio.OpenMicrophoneSettings()
	}
	return audio.ErrMicNotAuthorized
}
