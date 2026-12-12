//go:build linux

// classwatch prints the class of the window in front, each time it changes,
// using the same KWin script LucidType uses. A developer tool, never shipped.
//
//	classwatch [-for 10s]
//
// It presses no keys and changes no window. Don't run it while LucidType
// is running: both use the same script name, and the later one wins.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/TeeJS/lucidtype/internal/linux/kwin"
)

func main() {
	d := flag.Duration("for", 10*time.Second, "how long to watch")
	flag.Parse()
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		fmt.Fprintln(os.Stderr, "classwatch:", err)
		os.Exit(1)
	}
	defer conn.Close()
	start := time.Now()
	err = kwin.Watch(conn, func(class string) {
		fmt.Printf("%6.2fs front window class: %q\n", time.Since(start).Seconds(), class)
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "classwatch:", err)
		os.Exit(1)
	}
	time.Sleep(*d)
	kwin.Stop(conn)
	fmt.Println("classwatch: script unloaded")
}
