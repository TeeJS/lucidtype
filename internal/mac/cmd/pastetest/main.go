//go:build darwin

// pastetest: hands-on check of internal/mac/paste.
//
//	go run ./internal/mac/cmd/pastetest ax              # Accessibility granted?
//	go run ./internal/mac/cmd/pastetest ax -prompt      # ...and ask macOS to prompt
//	go run ./internal/mac/cmd/pastetest settings        # open the Accessibility page
//	go run ./internal/mac/cmd/pastetest front           # which app is in front
//	go run ./internal/mac/cmd/pastetest copy            # copy the selection, print it
//	go run ./internal/mac/cmd/pastetest roundtrip       # full LucidType loop (below)
//
// copy and roundtrip wait -delay seconds first (default 3) so you can click
// into another app and highlight some text before they act.
//
// roundtrip is the whole review-and-apply flow without the window:
// remember the front app, Cmd+C its selection, UPPERCASE it (stand-in for
// the LLM), Activate the app again, check it really is in front, then
// write the clipboard and Cmd+V so the selection is replaced in place.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/TeeJS/lucidtype/internal/mac/paste"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	cmd := os.Args[1]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	delay := fs.Duration("delay", 3*time.Second, "wait before acting (time to switch apps)")
	prompt := fs.Bool("prompt", false, "ax: also ask macOS to show its permission prompt")
	_ = fs.Parse(os.Args[2:])

	switch cmd {
	case "ax":
		fmt.Println("Accessibility granted:", paste.AXTrusted(*prompt))
	case "settings":
		paste.OpenAccessibilitySettings()
		fmt.Println("opened System Settings > Privacy & Security > Accessibility")
	case "front":
		a := paste.FrontmostApp()
		fmt.Printf("frontmost: %s (pid %d, is us: %v)\n", a.Name, a.PID, a.IsSelf())
	case "copy":
		wait(*delay)
		requireAX()
		a := paste.FrontmostApp()
		text, err := paste.CopySelection(time.Second)
		if err != nil {
			fail("%v", err)
		}
		fmt.Printf("copied %d chars from %s: %q\n", len(text), a.Name, text)
	case "roundtrip":
		wait(*delay)
		requireAX()
		src := paste.FrontmostApp()
		text, err := paste.CopySelection(time.Second)
		if err != nil {
			fail("%v", err)
		}
		fmt.Printf("copied from %s (pid %d): %q\n", src.Name, src.PID, text)

		// In LucidType the review window would be on screen at this point.
		// Rule: Activate the source BEFORE hiding that window.
		ok := paste.Activate(src)
		time.Sleep(200 * time.Millisecond)
		if front := paste.FrontmostApp(); front.PID != src.PID {
			fail("not pasting: %s is in front, not %s (Activate returned %v)", front.Name, src.Name, ok)
		}
		if err := paste.WriteText(strings.ToUpper(text)); err != nil {
			fail("%v", err)
		}
		time.Sleep(50 * time.Millisecond)
		paste.PasteCmdV()
		fmt.Printf("pasted %q over the selection in %s\n", strings.ToUpper(text), src.Name)
	default:
		usage()
	}
}

func wait(d time.Duration) {
	if d > 0 {
		fmt.Printf("acting in %v: click into an app and highlight text…\n", d)
		time.Sleep(d)
	}
}

func requireAX() {
	if !paste.AXTrusted(false) {
		fail("Accessibility not granted: run `pastetest settings` and switch this app on")
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: pastetest ax [-prompt] | settings | front | copy [-delay 3s] | roundtrip [-delay 3s]")
	os.Exit(2)
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "pastetest: "+format+"\n", args...)
	os.Exit(1)
}
