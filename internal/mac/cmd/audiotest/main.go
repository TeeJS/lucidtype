//go:build darwin

// audiotest: hands-on check of internal/mac/audio.
//
//	go run ./internal/mac/cmd/audiotest                     # devices + permission
//	go run ./internal/mac/cmd/audiotest -request            # show the mic prompt
//	go run ./internal/mac/cmd/audiotest -settings           # open Privacy > Microphone
//	go run ./internal/mac/cmd/audiotest -record out.wav     # 5 s from the default mic
//	go run ./internal/mac/cmd/audiotest -record out.wav -device BuiltInMicrophoneDevice -secs 3
//	go run ./internal/mac/cmd/audiotest -volume 70          # set the default mic's input level
//
// While recording it prints a level bar four times a second and, at the
// end, checks the frames: every one exactly 20 ms, none dropped.
package main

import (
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/TeeJS/lucidtype/internal/mac/audio"
)

const sampleRate = 48000 // what LucidType records at, on Windows and Mac

func main() {
	record := flag.String("record", "", "record to this WAV file")
	device := flag.String("device", "", "device ID to record from (default: system default)")
	secs := flag.Int("secs", 5, "seconds to record")
	request := flag.Bool("request", false, "ask for the Microphone permission (shows the macOS prompt)")
	settings := flag.Bool("settings", false, "open System Settings > Privacy > Microphone")
	volume := flag.Int("volume", -1, "set the input volume (0-100) of -device or the default mic")
	flag.Parse()

	if *settings {
		audio.OpenMicrophoneSettings()
		fmt.Println("opened System Settings > Privacy & Security > Microphone")
		return
	}
	if *request {
		fmt.Println("asking for the Microphone permission…")
		fmt.Println("allowed:", audio.RequestMicAccess())
	}
	fmt.Println("Microphone permission:", audio.MicAuthorization())

	devs, err := audio.ListDevices()
	if err != nil {
		fail("%v", err)
	}
	fmt.Printf("%d microphone(s):\n", len(devs))
	for _, d := range devs {
		mark := " "
		if d.IsDefault {
			mark = "*"
		}
		vol := "volume: not settable"
		if v, err := audio.InputVolume(d.ID); err == nil {
			vol = fmt.Sprintf("volume: %d%%", v)
		}
		fmt.Printf(" %s %-40q id=%q  %s\n", mark, d.Name, d.ID, vol)
	}

	if *volume >= 0 {
		before, _ := audio.InputVolume(*device)
		if err := audio.SetInputVolume(*device, *volume); err != nil {
			fmt.Println("set volume:", err)
		} else {
			after, _ := audio.InputVolume(*device)
			fmt.Printf("input volume: %d%% → %d%%\n", before, after)
		}
	}

	if *record != "" {
		rec(*record, *device, *secs)
	}
}

func rec(path, device string, secs int) {
	s, err := audio.Open(device, sampleRate)
	if errors.Is(err, audio.ErrMicNotAuthorized) {
		fail("%v\nrun with -request, or -settings to switch it on", err)
	}
	if err != nil {
		fail("%v", err)
	}
	fmt.Printf("recording %d s from %q at %d Hz…\n", secs, s.Device().Name, s.SampleRate())

	var pcm []byte
	want := audio.FrameBytes(sampleRate)
	bad, n := 0, 0
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	deadline := time.After(time.Duration(secs) * time.Second)
loop:
	for {
		select {
		case f := <-s.Frames():
			n++
			if len(f) != want {
				bad++
			}
			pcm = append(pcm, f...)
		case <-tick.C:
			l := s.Level()
			fmt.Printf("  level %3d %s\n", l, strings.Repeat("█", l/4))
		case <-deadline:
			break loop
		}
	}
	_ = s.Close()
	for f := range s.Frames() { // anything still queued
		n++
		pcm = append(pcm, f...)
	}

	if err := writeWAV(path, pcm); err != nil {
		fail("%v", err)
	}
	fmt.Printf("wrote %s: %d frames (%.2f s), wrong-size frames: %d, dropped: %d\n",
		path, n, float64(n)*audio.FrameMs/1000, bad, s.Dropped())
}

// writeWAV writes 16-bit mono PCM with a standard 44-byte header.
func writeWAV(path string, pcm []byte) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	le := binary.LittleEndian
	h := make([]byte, 44)
	copy(h[0:], "RIFF")
	le.PutUint32(h[4:], uint32(36+len(pcm)))
	copy(h[8:], "WAVEfmt ")
	le.PutUint32(h[16:], 16)
	le.PutUint16(h[20:], 1) // PCM
	le.PutUint16(h[22:], 1) // mono
	le.PutUint32(h[24:], sampleRate)
	le.PutUint32(h[28:], sampleRate*2)
	le.PutUint16(h[32:], 2)
	le.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	le.PutUint32(h[40:], uint32(len(pcm)))
	if _, err := f.Write(h); err != nil {
		return err
	}
	_, err = f.Write(pcm)
	return err
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "audiotest: "+format+"\n", args...)
	os.Exit(1)
}
