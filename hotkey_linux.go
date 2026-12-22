//go:build linux

// hotkey_linux.go: global hotkeys on Linux.
//
// Wayland has no way for an app to grab a key by itself. The sanctioned
// route is the desktop's "GlobalShortcuts" service (an XDG desktop portal,
// reached over D-Bus): LucidType registers NAMED ACTIONS ("Dictate",
// "Clean up", "Rewrite") and proposes a key for each, and the desktop
// decides. KDE shows one "Global Shortcuts Requested" box the first time;
// after that the keys belong to KDE (System Settings → Shortcuts), and the
// key in LucidType's own settings is only the first proposal.
//
// So "registered" here means: the desktop bound a key to the action. An
// action the desktop left without a key is reported as a failure, so the
// shared code (hotkeystatus.go) tells the user instead of staying silent.
//
// The portal tells us about both the press (Activated) and the release
// (Deactivated), which is what push-to-talk needs.
package main

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

type hotkeyMod uint8

const (
	modCtrl hotkeyMod = 1 << iota
	modAlt
	modShift
	modWin
)

// hotkeyKey is 1 + the key's position in linuxKeyNames (0 = no key).
type hotkeyKey uint16

var modifierByName = map[string]hotkeyMod{
	"ctrl": modCtrl, "alt": modAlt, "shift": modShift, "win": modWin,
}

// linuxKeyNames are the config-file key names, lower case. "`" is accepted
// as another spelling of "backtick", as on Windows and the Mac.
var linuxKeyNames = func() []string {
	out := []string{"`"}
	for _, k := range AllowedKeys {
		out = append(out, strings.ToLower(k))
	}
	return out
}()

var keyByName = func() map[string]hotkeyKey {
	m := map[string]hotkeyKey{}
	for i, n := range linuxKeyNames {
		m[n] = hotkeyKey(i + 1)
	}
	return m
}()

// portalTrigger writes a key combination the way the portal expects it
// (the XDG "shortcuts" format): CTRL, ALT, SHIFT, LOGO, then the key's
// XKB name. Example: Ctrl+Shift+Space → "CTRL+SHIFT+space".
func portalTrigger(mods []hotkeyMod, key hotkeyKey) string {
	var have hotkeyMod
	for _, m := range mods {
		have |= m
	}
	parts := []string{}
	for _, m := range []struct {
		bit  hotkeyMod
		name string
	}{{modCtrl, "CTRL"}, {modAlt, "ALT"}, {modShift, "SHIFT"}, {modWin, "LOGO"}} {
		if have&m.bit != 0 {
			parts = append(parts, m.name)
		}
	}
	if key == 0 || int(key) > len(linuxKeyNames) {
		return strings.Join(parts, "+")
	}
	name := linuxKeyNames[key-1]
	switch {
	case name == "`" || name == "backtick":
		name = "grave"
	case len(name) > 1 && name[0] == 'f': // f1..f12 → F1..F12
		name = strings.ToUpper(name)
	}
	return strings.Join(append(parts, name), "+")
}

// hotkeyEvent is one press or release.
type hotkeyEvent struct{}

// platformHotkey is one named action registered with the desktop.
type platformHotkey struct {
	mods   []hotkeyMod
	key    hotkeyKey
	action string // set by namePlatformHotkey before Register
	down   chan hotkeyEvent
	up     chan hotkeyEvent
}

func newPlatformHotkey(mods []hotkeyMod, key hotkeyKey) *platformHotkey {
	return &platformHotkey{mods: mods, key: key,
		down: make(chan hotkeyEvent, 1), up: make(chan hotkeyEvent, 1)}
}

// namePlatformHotkey gives the hotkey its action ("dictation", "cleanup",
// "rewrite"): the name the desktop files it under.
func namePlatformHotkey(hk *platformHotkey, action string) { hk.action = action }

func (hk *platformHotkey) Keydown() <-chan hotkeyEvent { return hk.down }
func (hk *platformHotkey) Keyup() <-chan hotkeyEvent   { return hk.up }

// portalDescription is the action's name in KDE's shortcut list.
func portalDescription(action string) string {
	switch action {
	case hotkeyActionDictation:
		return "Dictate"
	case hotkeyActionCleanup:
		return "Clean up the selected text"
	case hotkeyActionRewrite:
		return "Rewrite the selected text"
	case hotkeyActionPasteLast:
		return "Paste the last dictation again"
	}
	return action
}

// errNoKeyAssigned: the desktop registered the action but bound no key to
// it (the user cancelled KDE's box, or another app already has the key).
var errNoKeyAssigned = errors.New(desktopNoKeyText)

func registerPlatformHotkey(hk *platformHotkey) error {
	if nativeHotkeysBlocked() {
		return errNativeHotkeysBlocked
	}
	return shortcuts.register(hk)
}

func unregisterPlatformHotkey(hk *platformHotkey) error {
	if nativeHotkeysBlocked() {
		return errNativeHotkeysBlocked
	}
	shortcuts.unregister(hk)
	return nil
}

// reregisterOffUIThread: registering waits for the desktop (the first time,
// for the user to answer KDE's box), so it must never run on the UI thread.
const reregisterOffUIThread = true

const osName = "Linux"

// pasteKeyName is the paste key as the user knows it. pasteFailuresToldByOS:
// nothing on Linux explains a failed paste, so LucidType does (failures.go).
const (
	pasteKeyName          = "Ctrl+V"
	pasteFailuresToldByOS = false
)

// isHotkeyInUse: the desktop doesn't say why it bound no key, so we don't
// claim "another program has it".
func isHotkeyInUse(error) bool { return false }

// modifierLabel: Linux uses the same modifier names as the config file,
// except the Windows key, which KDE calls Meta.
func modifierLabel(name string) string {
	if name == "Win" {
		return "Meta"
	}
	return name
}

// hotkeysOwnedByDesktop: on Linux the desktop keeps the key for each
// hotkey; LucidType's own setting is only its first suggestion.
const (
	hotkeysOwnedByDesktop = true
	desktopName           = "KDE"
	desktopNoKeyText      = "the desktop gave this hotkey no key"
)

// hotkeyUnbound returns why a registered hotkey does nothing ("" if it has
// a key).
func hotkeyUnbound(hk *platformHotkey) string {
	if testing.Testing() {
		return "" // tests stub registration; there is no desktop to ask
	}
	if shortcuts.boundKey(hk.action) == "" {
		return errNoKeyAssigned.Error()
	}
	return ""
}

// desktopHotkeyKey is the key the desktop has set for an action, in the
// desktop's own words ("Ctrl+Space"), or "".
func desktopHotkeyKey(action string) string { return shortcuts.boundKey(action) }

// openDesktopHotkeySettings opens KDE's shortcut settings for LucidType.
//
// It asks the desktop's shortcut service to show LucidType's own shortcuts
// (ConfigureShortcuts, which also brings the window forward). If the
// desktop can't, it opens System Settings on the Shortcuts page instead.
// A notice says where to look, in case the window opens behind this one.
func openDesktopHotkeySettings() {
	go func() {
		shortcuts.mu.Lock()
		conn, session := shortcuts.conn, shortcuts.session
		shortcuts.mu.Unlock()
		opened := false
		if conn != nil && session != "" {
			call := conn.Object(portalBus, portalPath).Call(portalShortcuts+".ConfigureShortcuts", 0,
				session, "", map[string]dbus.Variant{})
			if call.Err == nil {
				opened = true
			} else {
				log.Printf("hotkeys: ConfigureShortcuts: %v; opening System Settings instead", call.Err)
			}
		}
		if !opened {
			openURL("systemsettings://kcm_keys")
		}
		raiseSystemSettings()
		showTrayNotice("KDE's shortcut settings are open",
			"Find LucidType in the list, click the action, and set its key. If you don't see the window, look for System Settings in your task bar.", false)
	}()
}

// refreshDesktopHotkeyStatuses re-reads every registered hotkey after the
// desktop changed the keys, so Settings and the "hotkey isn't working"
// notices follow what the user just did in KDE.
func refreshDesktopHotkeyStatuses() {
	shortcuts.mu.Lock()
	actions := make([]string, 0, len(shortcuts.wanted))
	for a := range shortcuts.wanted {
		actions = append(actions, a)
	}
	shortcuts.mu.Unlock()
	for _, a := range actions {
		st := getHotkeyStatus(a)
		if st.State != hotkeyOK && st.State != hotkeyFailed {
			continue
		}
		if shortcuts.boundKey(a) == "" {
			st.State, st.Err = hotkeyFailed, errNoKeyAssigned.Error()
		} else {
			st.State, st.Err = hotkeyOK, ""
		}
		setHotkeyStatus(a, st)
	}
}

// ---- the portal session ----

const (
	portalBus        = "org.freedesktop.portal.Desktop"
	portalPath       = "/org/freedesktop/portal/desktop"
	portalShortcuts  = "org.freedesktop.portal.GlobalShortcuts"
	portalRequest    = "org.freedesktop.portal.Request"
	portalBindWait   = 3 * time.Minute // the first run waits for the user to answer KDE's box
	portalBatchDelay = 400 * time.Millisecond
)

// bindRound is one BindShortcuts call covering every wanted action. The
// three hotkeys register at the same moment at startup; batching them into
// one round means KDE shows one box, not three.
type bindRound struct {
	done     chan struct{}
	err      error
	triggers map[string]string // action → the key the desktop bound ("" = none)
}

type shortcutPortal struct {
	mu      sync.Mutex
	wanted  map[string]*platformHotkey // by action
	pending *bindRound
	bindMu  sync.Mutex // one bind at a time

	conn     *dbus.Conn
	sender   string
	session  dbus.ObjectPath
	seq      int
	waiters  map[dbus.ObjectPath]chan *dbus.Signal
	triggers map[string]string
	held     map[string]bool // actions whose key is down right now
}

var shortcuts = &shortcutPortal{wanted: map[string]*platformHotkey{}, waiters: map[dbus.ObjectPath]chan *dbus.Signal{}}

func (p *shortcutPortal) register(hk *platformHotkey) error {
	if hk.action == "" {
		return errors.New("hotkey has no action name")
	}
	p.mu.Lock()
	p.wanted[hk.action] = hk
	round := p.scheduleLocked()
	p.mu.Unlock()

	<-round.done
	if round.err != nil {
		return round.err
	}
	return nil // a hotkey the desktop gave no key is reported by hotkeyUnbound
}

func (p *shortcutPortal) unregister(hk *platformHotkey) {
	p.mu.Lock()
	if p.wanted[hk.action] == hk {
		delete(p.wanted, hk.action)
		p.scheduleLocked()
	}
	p.mu.Unlock()
}

func (p *shortcutPortal) setHeld(action string, held bool) {
	p.mu.Lock()
	if p.held == nil {
		p.held = map[string]bool{}
	}
	if held {
		p.held[action] = true
	} else {
		delete(p.held, action)
	}
	p.mu.Unlock()
}

// waitHotkeysReleased waits until no hotkey is being held (at most max),
// then a moment more for the modifier keys to come up. LucidType's own
// Ctrl+C / Ctrl+V would otherwise arrive as, say, Ctrl+Alt+Shift+C, which
// copies nothing.
func waitHotkeysReleased(max time.Duration) {
	deadline := time.Now().Add(max)
	for time.Now().Before(deadline) {
		shortcuts.mu.Lock()
		n := len(shortcuts.held)
		shortcuts.mu.Unlock()
		if n == 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	time.Sleep(180 * time.Millisecond)
}

// boundKey returns the key the desktop bound to an action, as the desktop
// describes it (e.g. "Ctrl+Space"), or "" if none.
func (p *shortcutPortal) boundKey(action string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.triggers[action]
}

func (p *shortcutPortal) scheduleLocked() *bindRound {
	if p.pending == nil {
		p.pending = &bindRound{done: make(chan struct{})}
		time.AfterFunc(portalBatchDelay, p.runBind)
	}
	return p.pending
}

func (p *shortcutPortal) runBind() {
	p.bindMu.Lock()
	defer p.bindMu.Unlock()

	p.mu.Lock()
	round := p.pending
	p.pending = nil
	want := make([]*platformHotkey, 0, len(p.wanted))
	for _, hk := range p.wanted {
		want = append(want, hk)
	}
	p.mu.Unlock()

	round.triggers, round.err = p.bind(want)
	if round.err != nil {
		log.Printf("hotkeys: desktop shortcut service: %v", round.err)
	}
	p.mu.Lock()
	p.triggers = round.triggers
	p.mu.Unlock()
	close(round.done)
}

// connect opens LucidType's own D-Bus connection and starts routing its
// signals. Done once; a later failure reconnects.
func (p *shortcutPortal) connect() error {
	if p.conn != nil && p.conn.Connected() {
		return nil
	}
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return fmt.Errorf("no session D-Bus: %w", err)
	}
	names := conn.Names()
	if len(names) == 0 {
		conn.Close()
		return errors.New("D-Bus gave this connection no name")
	}
	p.conn = conn
	p.sender = strings.ReplaceAll(strings.TrimPrefix(names[0], ":"), ".", "_")
	p.session = ""
	registerPortalAppID(conn)

	for _, member := range []string{"Activated", "Deactivated", "ShortcutsChanged"} {
		if err := conn.AddMatchSignal(dbus.WithMatchInterface(portalShortcuts), dbus.WithMatchMember(member)); err != nil {
			return fmt.Errorf("subscribing to %s: %w", member, err)
		}
	}
	if err := conn.AddMatchSignal(dbus.WithMatchInterface(portalRequest), dbus.WithMatchMember("Response")); err != nil {
		return fmt.Errorf("subscribing to portal answers: %w", err)
	}
	ch := make(chan *dbus.Signal, 32)
	conn.Signal(ch)
	go p.route(ch)
	return nil
}

// route delivers the portal's signals: answers to the request that is
// waiting for them, presses and releases to the hotkey's channels.
func (p *shortcutPortal) route(ch <-chan *dbus.Signal) {
	for sig := range ch {
		switch sig.Name {
		case portalRequest + ".Response":
			p.mu.Lock()
			w := p.waiters[sig.Path]
			delete(p.waiters, sig.Path)
			p.mu.Unlock()
			if w != nil {
				w <- sig
			}
		case portalShortcuts + ".Activated", portalShortcuts + ".Deactivated":
			if len(sig.Body) < 2 {
				continue
			}
			session, _ := sig.Body[0].(dbus.ObjectPath)
			action, _ := sig.Body[1].(string)
			p.mu.Lock()
			hk := p.wanted[action]
			mine := session == p.session
			p.mu.Unlock()
			if hk == nil || !mine {
				continue
			}
			out := hk.down
			if strings.HasSuffix(sig.Name, ".Deactivated") {
				out = hk.up
				p.setHeld(action, false)
			} else {
				p.setHeld(action, true)
			}
			select {
			case out <- hotkeyEvent{}:
			default: // the loop hasn't taken the last one yet; a second is no news
			}
		case portalShortcuts + ".ShortcutsChanged":
			if len(sig.Body) < 2 {
				continue
			}
			t := portalTriggers(sig.Body[1])
			p.mu.Lock()
			p.triggers = t
			p.mu.Unlock()
			log.Printf("hotkeys: the desktop changed the keys: %v", t)
			go refreshDesktopHotkeyStatuses()
		}
	}
}

// request makes one portal call that answers later with a Response signal,
// and waits for that answer.
func (p *shortcutPortal) request(method string, wait time.Duration, build func(token string) []any) (map[string]dbus.Variant, error) {
	p.seq++
	token := fmt.Sprintf("lucidtype%d", p.seq)
	path := dbus.ObjectPath(fmt.Sprintf("%s/request/%s/%s", portalPath, p.sender, token))
	answer := make(chan *dbus.Signal, 1)
	p.mu.Lock()
	p.waiters[path] = answer
	p.mu.Unlock()
	drop := func() { p.mu.Lock(); delete(p.waiters, path); p.mu.Unlock() }

	call := p.conn.Object(portalBus, portalPath).Call(portalShortcuts+"."+method, 0, build(token)...)
	if call.Err != nil {
		drop()
		return nil, fmt.Errorf("%s: %w", method, call.Err)
	}
	select {
	case sig := <-answer:
		if len(sig.Body) < 2 {
			return nil, fmt.Errorf("%s: malformed answer", method)
		}
		code, _ := sig.Body[0].(uint32)
		results, _ := sig.Body[1].(map[string]dbus.Variant)
		if code != 0 {
			return nil, fmt.Errorf("%s was refused or cancelled (code %d)", method, code)
		}
		return results, nil
	case <-time.After(wait):
		drop()
		return nil, fmt.Errorf("%s: no answer from the desktop after %s", method, wait)
	}
}

// portalShortcut is one entry of BindShortcuts' a(sa{sv}) argument.
type portalShortcut struct {
	ID    string
	Props map[string]dbus.Variant
}

// bind (re)creates the session with exactly the wanted actions and returns
// the key the desktop bound to each.
func (p *shortcutPortal) bind(want []*platformHotkey) (map[string]string, error) {
	if err := p.connect(); err != nil {
		return nil, err
	}
	if p.session != "" { // one BindShortcuts per session: start a fresh one
		p.conn.Object(portalBus, p.session).Call("org.freedesktop.portal.Session.Close", 0)
		p.mu.Lock()
		p.session = ""
		p.mu.Unlock()
	}
	if len(want) == 0 {
		return map[string]string{}, nil
	}
	res, err := p.request("CreateSession", 15*time.Second, func(token string) []any {
		return []any{map[string]dbus.Variant{
			"handle_token":         dbus.MakeVariant(token),
			"session_handle_token": dbus.MakeVariant(token + "s"),
		}}
	})
	if err != nil {
		return nil, err
	}
	handle, _ := res["session_handle"].Value().(string)
	if handle == "" {
		return nil, errors.New("CreateSession: the desktop returned no session")
	}
	p.mu.Lock()
	p.session = dbus.ObjectPath(handle)
	p.mu.Unlock()

	list := make([]portalShortcut, 0, len(want))
	for _, hk := range want {
		list = append(list, portalShortcut{ID: hk.action, Props: map[string]dbus.Variant{
			"description":       dbus.MakeVariant(portalDescription(hk.action)),
			"preferred_trigger": dbus.MakeVariant(portalTrigger(hk.mods, hk.key)),
		}})
	}
	res, err = p.request("BindShortcuts", portalBindWait, func(token string) []any {
		return []any{p.session, list, "", map[string]dbus.Variant{"handle_token": dbus.MakeVariant(token)}}
	})
	if err != nil {
		return nil, err
	}
	t := map[string]string{}
	if v, ok := res["shortcuts"]; ok {
		t = portalTriggers(v)
	}
	log.Printf("hotkeys: the desktop bound %v", t)
	return t, nil
}

// portalTriggers reads an a(sa{sv}) list of shortcuts into action → key.
// The value arrives either bare or wrapped in a Variant, depending on
// whether it came from a signal or from a results dictionary.
func portalTriggers(v any) map[string]string {
	out := map[string]string{}
	if vv, ok := v.(dbus.Variant); ok {
		v = vv.Value()
	}
	rows, _ := v.([][]any)
	for _, row := range rows {
		if len(row) < 2 {
			continue
		}
		id, _ := row[0].(string)
		props, _ := row[1].(map[string]dbus.Variant)
		desc, _ := props["trigger_description"].Value().(string)
		if id != "" {
			out[id] = desc
		}
	}
	return out
}
