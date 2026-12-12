//go:build linux

// Package kwin tells which window is in front, on KDE.
//
// Wayland doesn't tell an app which window has focus, but KDE's window
// manager (KWin) will tell a script it runs. Watch loads a short KWin
// script that reports the front window's class (its app id, such as
// "org.kde.konsole") over the session bus each time the front window
// changes. Nothing else about the window is reported: no title, no content.
package kwin

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	objectPath = "/io/github/TeeJS/LucidType/ActiveWindow"
	iface      = "io.github.TeeJS.LucidType.ActiveWindow"
	scriptName = "lucidtype-active-window"
)

type receiver struct{ onClass func(string) }

// Active is called by the KWin script with the front window's class.
func (r receiver) Active(class string) *dbus.Error {
	r.onClass(class)
	return nil
}

// scriptText is the KWin script. KWin 6 names the signal windowActivated;
// KWin 5 called it clientActivated.
func scriptText(busName string) string {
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
`, busName, objectPath, iface)
}

// Watch loads the script and keeps it loaded. onClass is called with the
// front window's class on every change, and with "" when KWin goes away or
// restarts (Plasma can restart KWin and keep the apps; the script is then
// gone, so what it said no longer holds, and it is loaded again).
func Watch(conn *dbus.Conn, onClass func(class string)) error {
	if err := conn.Export(receiver{onClass}, objectPath, iface); err != nil {
		return err
	}
	if err := conn.AddMatchSignal(
		dbus.WithMatchInterface("org.freedesktop.DBus"),
		dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, "org.kde.KWin"),
	); err != nil {
		return err
	}
	changes := make(chan *dbus.Signal, 8)
	conn.Signal(changes)
	go func() {
		for sig := range changes {
			if sig.Name != "org.freedesktop.DBus.NameOwnerChanged" || len(sig.Body) < 3 {
				continue
			}
			if name, _ := sig.Body[0].(string); name != "org.kde.KWin" {
				continue
			}
			onClass("")
			if owner, _ := sig.Body[2].(string); owner == "" {
				log.Print("active window: KWin went away")
				continue
			}
			time.Sleep(2 * time.Second) // let KWin finish starting
			if err := load(conn); err != nil {
				log.Printf("active window: KWin is back but the script didn't load (%v)", err)
			}
		}
	}()
	return load(conn)
}

// load writes and loads the script. An older copy (a LucidType that didn't
// exit cleanly) is unloaded first.
func load(conn *dbus.Conn) error {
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
	if err := os.WriteFile(file, []byte(scriptText(names[0])), 0o600); err != nil {
		return err
	}
	scripting := conn.Object("org.kde.KWin", "/Scripting")
	scripting.Call("org.kde.kwin.Scripting.unloadScript", 0, scriptName)
	var id int32
	if err := scripting.Call("org.kde.kwin.Scripting.loadScript", 0, file, scriptName).Store(&id); err != nil {
		return fmt.Errorf("KWin didn't load the script: %w", err)
	}
	if id < 0 {
		return fmt.Errorf("KWin refused the script")
	}
	// KWin 6 keeps each script at /Scripting/Script<id>; KWin 5 at /<id>.
	// Failing both, ask KWin to start every loaded script that isn't running.
	how := fmt.Sprintf("/Scripting/Script%d", id)
	err = conn.Object("org.kde.KWin", dbus.ObjectPath(how)).Call("org.kde.kwin.Script.run", 0).Err
	if err != nil {
		how = fmt.Sprintf("/%d", id)
		err = conn.Object("org.kde.KWin", dbus.ObjectPath(how)).Call("org.kde.kwin.Script.run", 0).Err
	}
	if err != nil {
		how = "Scripting.start"
		err = scripting.Call("org.kde.kwin.Scripting.start", 0).Err
	}
	if err != nil {
		return fmt.Errorf("KWin didn't start the script: %w", err)
	}
	log.Printf("active window: KWin script %d started (%s)", id, how)
	return nil
}

// Stop unloads the script. Best effort.
func Stop(conn *dbus.Conn) {
	conn.Object("org.kde.KWin", "/Scripting").Call("org.kde.kwin.Scripting.unloadScript", 0, scriptName)
}
