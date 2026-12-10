//go:build darwin

// Command stub is a stand-in for LucidType's real main until the UI lands
// on macOS. It exists only to prove the .app bundle works:
//
//  1. It asks for the microphone, so macOS shows its permission prompt
//     with the bundle's name and NSMicrophoneUsageDescription text, then
//     records 3 s and reports the peak level.
//  2. It starts the Apple-speech helper from Contents/MacOS/ and waits
//     until it's ready.
//
// When run as an app (`open LucidType.app`), stdout goes nowhere, so it
// also writes everything to ~/Library/Logs/LucidType/stub.log.
//
// build-app.sh builds this by default (GO_PKG=./packaging/mac/stub); once
// the root package builds on darwin, it builds that instead.
package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/TeeJS/lucidtype/internal/mac/audio"
	"github.com/TeeJS/lucidtype/internal/mac/speech"
)

func main() {
	home, _ := os.UserHomeDir()
	logDir := filepath.Join(home, "Library", "Logs", "LucidType")
	_ = os.MkdirAll(logDir, 0o755)
	out := io.Writer(os.Stdout)
	if f, err := os.Create(filepath.Join(logDir, "stub.log")); err == nil {
		defer f.Close()
		out = io.MultiWriter(os.Stdout, f)
	}
	log.SetOutput(out)
	log.SetFlags(log.Ltime | log.Lmicroseconds)

	exe, _ := os.Executable()
	log.Printf("LucidType stub, pid %d, %s", os.Getpid(), exe)

	// 1. Microphone. The first time, this shows macOS's prompt and blocks
	// until the user answers it.
	st := audio.MicAuthorization()
	log.Printf("mic permission: %s", st)
	if st == audio.NotDetermined {
		log.Printf("asking for the microphone (macOS prompt should be on screen)")
		log.Printf("mic granted: %v", audio.RequestMicAccess())
	}
	if s, err := audio.Open("", 48000); err != nil {
		log.Printf("mic open: %v", err)
	} else {
		peak, frames := 0, 0
		end := time.After(3 * time.Second)
	rec:
		for {
			select {
			case <-s.Frames():
				frames++
			case <-end:
				break rec
			}
			if l := s.Level(); l > peak {
				peak = l
			}
		}
		s.Close()
		log.Printf("mic: %s, %d frames in 3 s, peak level %d", s.Device().Name, frames, peak)
	}

	// 2. Apple-speech helper, from next to this executable.
	helper := speech.DefaultHelperPath()
	log.Printf("speech helper %s, offered: %v", helper, speech.Available(helper))
	srv := speech.New(speech.Options{Log: func(m string) {
		if len(m) > 160 {
			m = m[:160] + "…"
		}
		log.Print(m)
	}})
	if err := srv.Start(); err != nil {
		log.Printf("speech start: %v", err)
	} else {
		deadline := time.Now().Add(15 * time.Second)
		for !srv.Status().Ready && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
		log.Printf("speech: %s", fmt.Sprintf("%+v", srv.Status()))
		srv.Stop()
		log.Printf("speech helper stopped: running=%v", srv.Status().Running)
	}
	log.Printf("done")
}
