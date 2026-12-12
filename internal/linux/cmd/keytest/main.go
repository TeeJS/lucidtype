//go:build linux

// keytest presses key chords on LucidType's virtual keyboard, for testing
// which paste key an app accepts. It is a developer tool, never shipped.
//
//	keytest [-wait 500ms] [-gap 1s] ctrl+v ctrl+shift+v shift+insert ctrl+s
//
// It waits -wait after creating the keyboard (the desktop needs a moment to
// accept a new one), then presses each chord in order, -gap apart, printing
// one line per chord. Known keys: ctrl, shift, c, v, s, insert.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/TeeJS/lucidtype/internal/linux/uinput"
)

var keys = map[string]int{
	"ctrl":   uinput.KeyLeftCtrl,
	"shift":  uinput.KeyLeftShift,
	"c":      uinput.KeyC,
	"v":      uinput.KeyV,
	"s":      uinput.KeyS,
	"insert": uinput.KeyInsert,
}

func main() {
	wait := flag.Duration("wait", 500*time.Millisecond, "pause after creating the keyboard")
	gap := flag.Duration("gap", time.Second, "pause between chords")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: keytest [-wait d] [-gap d] chord...   e.g. ctrl+shift+v")
		os.Exit(2)
	}
	var chords [][]int
	for _, arg := range flag.Args() {
		var chord []int
		for _, name := range strings.Split(strings.ToLower(arg), "+") {
			code, ok := keys[name]
			if !ok {
				fmt.Fprintf(os.Stderr, "keytest: unknown key %q in %q\n", name, arg)
				os.Exit(2)
			}
			chord = append(chord, code)
		}
		chords = append(chords, chord)
	}
	kb, err := uinput.Open("LucidType key test")
	if err != nil {
		fmt.Fprintln(os.Stderr, "keytest:", err)
		os.Exit(1)
	}
	defer kb.Close()
	time.Sleep(*wait)
	for i, chord := range chords {
		if i > 0 {
			time.Sleep(*gap)
		}
		if err := kb.Chord(chord...); err != nil {
			fmt.Fprintf(os.Stderr, "keytest: %s: %v\n", flag.Arg(i), err)
			os.Exit(1)
		}
		fmt.Printf("pressed %s\n", flag.Arg(i))
	}
}
