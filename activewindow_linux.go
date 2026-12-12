//go:build linux

package main

// activewindow_linux.go: which window is in front, on KDE (internal/linux/
// kwin does the asking). The only use is choosing the paste key
// (internal/termclass). On a desktop without KWin no class is ever known, and
// LucidType pastes with Ctrl+V as before.

import (
	"log"
	"sync"
	"testing"

	"github.com/TeeJS/lucidtype/internal/linux/kwin"
	"github.com/TeeJS/lucidtype/internal/termclass"
)

var (
	activeWindowMu    sync.Mutex
	activeWindowClass string
)

// frontWindowClass returns the class of the window in front, or "" when
// the desktop hasn't said.
func frontWindowClass() string {
	activeWindowMu.Lock()
	defer activeWindowMu.Unlock()
	return activeWindowClass
}

// frontWindowIsTerminal reports whether the window in front is a terminal.
func frontWindowIsTerminal() bool { return termclass.Is(frontWindowClass()) }

func init() {
	if testing.Testing() {
		return
	}
	go func() {
		conn, err := sessionBus()
		if err == nil {
			err = kwin.Watch(conn, func(class string) {
				activeWindowMu.Lock()
				activeWindowClass = class
				activeWindowMu.Unlock()
			})
		}
		if err != nil {
			log.Printf("active window: not watching (%v); terminals paste with Ctrl+V", err)
		}
	}()
}

// stopWatchingActiveWindow unloads the KWin script. Best effort.
func stopWatchingActiveWindow() {
	if conn, err := sessionBus(); err == nil {
		kwin.Stop(conn)
	}
}
