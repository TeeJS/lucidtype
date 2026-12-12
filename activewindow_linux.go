//go:build linux

package main

// activewindow_linux.go: which window is in front, on KDE.
//
// Wayland doesn't tell an app which window has focus, but KDE's window
// manager (KWin) will tell a script it runs. LucidType loads a three-line
// KWin script that reports the front window's class (its app id, such as
// "org.kde.konsole") to LucidType over the session bus each time the front
// window changes. Nothing else about the window is reported: no title, no
// content. The only use is choosing the paste key (terminals.go).
//
// On a desktop without KWin nothing is loaded, no class is ever known, and
// LucidType pastes with Ctrl+V as before.

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/godbus/dbus/v5"
)

const (
	activeWindowPath   = "/io/github/TeeJS/LucidType/ActiveWindow"
	activeWindowIface  = "io.github.TeeJS.LucidType.ActiveWindow"
	activeWindowScript = "lucidtype-active-window"
)

var (
	activeWindowMu    sync.Mutex
	activeWindowClass string
)

// activeWindowReceiver is the object KWin's script calls.
type activeWindowReceiver struct{}

// Active is called by the KWin script with the front window's class.
func (activeWindowReceiver) Active(class string) *dbus.Error {
	activeWindowMu.Lock()
	activeWindowClass = class
	activeWindowMu.Unlock()
	return nil
}

// frontWindowClass returns the class of the window in front, or "" when
// the desktop hasn't said.
func frontWindowClass() string {
	activeWindowMu.Lock()
	defer activeWindowMu.Unlock()
	return activeWindowClass
}

// frontWindowIsTerminal reports whether the window in front is a terminal.
func frontWindowIsTerminal() bool { return isTerminalClass(frontWindowClass()) }

func init() {
	if testing.Testing() {
		return
	}
	go func() {
		if err := watchActiveWindow(); err != nil {
			log.Printf("active window: not watching (%v); terminals paste with Ctrl+V", err)
		}
	}()
}

// activeWindowScriptText is the KWin script. KWin 6 names the signal
// windowActivated; KWin 5 called it clientActivated.
func activeWindowScriptText(busName string) string {
	return fmt.Sprintf(`function report(w) {
    callDBus(%q, %q, %q, "Active", w ? String(w.resourceClass) : "");
}
if (workspace.windowActivated) {
    workspace.windowActivated.connect(report);
    report(workspace.activeWindow);
} else {
    workspace.clientActivated.connect(report);
    report(workspace.activeClient);
}
`, busName, activeWindowPath, activeWindowIface)
}

// watchActiveWindow loads the KWin script. An older copy of the script (a
// LucidType that didn't exit cleanly) is unloaded first.
func watchActiveWindow() error {
	conn, err := sessionBus()
	if err != nil {
		return err
	}
	if err := conn.Export(activeWindowReceiver{}, activeWindowPath, activeWindowIface); err != nil {
		return err
	}
	names := conn.Names()
	if len(names) == 0 {
		return fmt.Errorf("the session bus gave no name")
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	file := filepath.Join(cache, "lucidtype", "active-window.js")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(file, []byte(activeWindowScriptText(names[0])), 0o600); err != nil {
		return err
	}
	scripting := conn.Object("org.kde.KWin", "/Scripting")
	scripting.Call("org.kde.kwin.Scripting.unloadScript", 0, activeWindowScript)
	var id int32
	if err := scripting.Call("org.kde.kwin.Scripting.loadScript", 0, file, activeWindowScript).Store(&id); err != nil {
		return fmt.Errorf("KWin didn't load the script: %w", err)
	}
	if id < 0 {
		return fmt.Errorf("KWin refused the script")
	}
	// KWin 6 keeps each script at /Scripting/Script<id>; KWin 5 at /<id>.
	run := conn.Object("org.kde.KWin", dbus.ObjectPath(fmt.Sprintf("/Scripting/Script%d", id))).
		Call("org.kde.kwin.Script.run", 0)
	if run.Err != nil {
		run = conn.Object("org.kde.KWin", dbus.ObjectPath(fmt.Sprintf("/%d", id))).
			Call("org.kde.kwin.Script.run", 0)
	}
	if run.Err != nil {
		return fmt.Errorf("KWin didn't start the script: %w", run.Err)
	}
	log.Print("active window: watching the front window's class through KWin")
	return nil
}

// stopWatchingActiveWindow unloads the KWin script. Best effort.
func stopWatchingActiveWindow() {
	conn, err := sessionBus()
	if err != nil {
		return
	}
	conn.Object("org.kde.KWin", "/Scripting").Call("org.kde.kwin.Scripting.unloadScript", 0, activeWindowScript)
}
