//go:build linux

// pastewatch presses the paste key LucidType would choose for the window
// in front: Ctrl+Shift+V when KDE says it is a terminal, Ctrl+V otherwise.
// It uses the same packages as the app (kwin, termclass, uinput). A
// developer tool, never shipped.
//
//	pastewatch [-wait 2s] [-gap 4s] [-n 3]
//
// It waits -wait, then presses the chosen key -n times, -gap apart, and
// prints the class and the key for each. Put the text on the clipboard and
// bring the target window to the front yourself between presses. Don't run
// it while LucidType is running (they share the KWin script name).
package main

import (
	"flag"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/TeeJS/lucidtype/internal/linux/kwin"
	"github.com/TeeJS/lucidtype/internal/linux/uinput"
	"github.com/TeeJS/lucidtype/internal/termclass"
)

func main() {
	wait := flag.Duration("wait", 2*time.Second, "pause before the first press")
	gap := flag.Duration("gap", 4*time.Second, "pause between presses")
	n := flag.Int("n", 3, "how many presses")
	flag.Parse()

	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		fmt.Fprintln(os.Stderr, "pastewatch:", err)
		os.Exit(1)
	}
	defer conn.Close()
	var (
		mu    sync.Mutex
		class string
	)
	start := time.Now()
	stamp := func() string { return fmt.Sprintf("%6.2fs", time.Since(start).Seconds()) }
	if err := kwin.Watch(conn, func(c string) {
		mu.Lock()
		class = c
		mu.Unlock()
		fmt.Printf("%s front window class: %q\n", stamp(), c)
	}); err != nil {
		fmt.Fprintln(os.Stderr, "pastewatch:", err)
		os.Exit(1)
	}
	defer kwin.Stop(conn)
	kb, err := uinput.Open("LucidType paste test")
	if err != nil {
		fmt.Fprintln(os.Stderr, "pastewatch:", err)
		os.Exit(1)
	}
	defer kb.Close()

	time.Sleep(*wait)
	for i := 0; i < *n; i++ {
		if i > 0 {
			time.Sleep(*gap)
		}
		mu.Lock()
		c := class
		mu.Unlock()
		name, chord := "ctrl+v", []int{uinput.KeyLeftCtrl, uinput.KeyV}
		if termclass.Is(c) {
			name, chord = "ctrl+shift+v", []int{uinput.KeyLeftCtrl, uinput.KeyLeftShift, uinput.KeyV}
		}
		if err := kb.Chord(chord...); err != nil {
			fmt.Fprintln(os.Stderr, "pastewatch:", err)
			os.Exit(1)
		}
		fmt.Printf("%s pressed %s for class %q\n", stamp(), name, c)
	}
}
