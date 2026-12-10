//go:build darwin

// hotkeytest: hands-on check of internal/mac/hotkey.
//
//	go run ./internal/mac/cmd/hotkeytest                 # Ctrl+Shift+`
//	go run ./internal/mac/cmd/hotkeytest -mods cmd,option -key space
//	go run ./internal/mac/cmd/hotkeytest -n 2            # exit after 2 presses
//
// It registers the chord, prints DOWN / UP with timings as you press it,
// and with -cycle also proves Unregister → Register works. No permission
// prompt should appear: Carbon hotkeys need none.
package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit

#import <AppKit/AppKit.h>

// runApp runs a minimal Cocoa event loop on the main thread. Carbon
// delivers hotkey events through it (in LucidType, Fyne runs this loop).
// Accessory policy = no Dock icon, no menu bar: we're a background helper.
static void runApp(void) {
	[NSApplication sharedApplication];
	[NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
	[NSApp run];
}
*/
import "C"

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/TeeJS/lucidtype/internal/mac/hotkey"
)

// The Cocoa loop must run on the process's FIRST thread. Locking here, in
// init, keeps main() on that thread.
func init() { runtime.LockOSThread() }

var modByName = map[string]hotkey.Modifier{
	"ctrl": hotkey.ModCtrl, "shift": hotkey.ModShift,
	"option": hotkey.ModOption, "alt": hotkey.ModAlt,
	"cmd": hotkey.ModCmd, "win": hotkey.ModWin,
}

func main() {
	modsFlag := flag.String("mods", "ctrl,shift", "comma-separated: ctrl, shift, option/alt, cmd/win")
	keyFlag := flag.String("key", "backtick", "key name, as in config.json (backtick, space, a, f5…)")
	n := flag.Int("n", 0, "exit after this many presses (0 = run until Ctrl+C)")
	cycle := flag.Bool("cycle", false, "unregister + re-register once before listening")
	flag.Parse()

	var mods []hotkey.Modifier
	for _, name := range strings.Split(*modsFlag, ",") {
		m, ok := modByName[strings.ToLower(strings.TrimSpace(name))]
		if !ok {
			fail("unknown modifier %q", name)
		}
		mods = append(mods, m)
	}
	key, ok := hotkey.LookupKey(*keyFlag)
	if !ok {
		fail("unknown key %q", *keyFlag)
	}
	hk := hotkey.New(mods, key)

	// Everything else runs off the main thread, while main() runs Cocoa.
	go func() {
		if err := hk.Register(); err != nil {
			fail("%v", err)
		}
		if *cycle {
			if err := hk.Unregister(); err != nil {
				fail("unregister: %v", err)
			}
			if err := hk.Register(); err != nil {
				fail("re-register: %v", err)
			}
			fmt.Println("unregister + re-register: OK")
		}
		fmt.Printf("registered %s; press it (Ctrl+C to quit)\n", hk)

		// Wait for DOWN, then UP, exactly like LucidType's dictation loop.
		// (DOWN and UP travel on separate channels; on a very quick tap both
		// can be waiting at once, so a select over both could print them in
		// the wrong order. Reading them in turn never can.)
		start, count := time.Now(), 0
		for {
			<-hk.Keydown()
			downAt := time.Now()
			fmt.Printf("%7.3fs DOWN\n", time.Since(start).Seconds())
			<-hk.Keyup()
			fmt.Printf("%7.3fs UP   (held %v)\n", time.Since(start).Seconds(),
				time.Since(downAt).Round(time.Millisecond))
			count++
			if *n > 0 && count >= *n {
				_ = hk.Unregister()
				fmt.Println("done")
				os.Exit(0)
			}
		}
	}()

	C.runApp()
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "hotkeytest: "+format+"\n", args...)
	os.Exit(1)
}
