//go:build darwin

// Package hotkey registers system-wide hotkeys on macOS with Carbon's
// RegisterEventHotKey.
//
// # Why our own package
//
// LucidType used golang.design/x/hotkey. From v0.5.0 on, that library's Mac
// code switched to a CGEventTap: a hook that sees EVERY keystroke on the
// system. That needs the Input Monitoring permission and is exactly the
// keylogger-shaped behaviour LucidType avoids on purpose (EDR products flag
// it). RegisterEventHotKey is the opposite: we tell macOS "wake me for
// THIS one chord" and macOS does the matching. No other keystroke ever
// reaches us, and no permission prompt is needed.
//
// # Same shape as golang.design/x/hotkey
//
// New(mods, key) → Register / Unregister, Keydown() / Keyup() channels, so
// the root package's hotkey code works unchanged with a different import on
// the Mac build.
//
// # The one rule: a main loop must be running
//
// Carbon delivers hotkey events through the app's main-thread event loop.
// Register and Unregister hop onto the main thread to do their work, so a
// Cocoa event loop (Fyne's, in LucidType) must be running; otherwise
// Register waits forever. Calling them FROM the main thread is fine too.
//
// One difference from Windows: macOS sends one key-down per press (no
// auto-repeat storm) and one key-up on release. LucidType's debounce logic
// (waitForRelease) works with either.
package hotkey

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Carbon -framework Foundation

#import <Carbon/Carbon.h>
#import <Foundation/Foundation.h>

// Implemented in Go (see macHotkeyEvent below).
extern void macHotkeyEvent(uint32_t id, int down);

// Our signature in every hotkey ID ('LTHK' = LucidType HotKey), so the
// handler can ignore hotkeys some other library in the process registered.
#define LT_SIGNATURE 0x4C54484B

static EventHandlerRef ltHandler = NULL;

// ltHotkeyHandler runs on the main thread for every pressed/released event.
static OSStatus ltHotkeyHandler(EventHandlerCallRef next, EventRef ev, void *ud) {
	EventHotKeyID hk;
	if (GetEventParameter(ev, kEventParamDirectObject, typeEventHotKeyID,
	                      NULL, sizeof(hk), NULL, &hk) != noErr) {
		return eventNotHandledErr;
	}
	if (hk.signature != LT_SIGNATURE) {
		return eventNotHandledErr; // not ours: let other handlers see it
	}
	macHotkeyEvent(hk.id, GetEventKind(ev) == kEventHotKeyPressed ? 1 : 0);
	return noErr;
}

// onMain runs a block on the main thread and waits. If we're already ON the
// main thread it just runs it: dispatch_sync to the queue you're on would
// deadlock (golang.design/x/hotkey v0.4.1 had exactly that bug).
static void onMain(dispatch_block_t block) {
	if ([NSThread isMainThread]) {
		block();
	} else {
		dispatch_sync(dispatch_get_main_queue(), block);
	}
}

// ltRegister installs the shared event handler (once) and registers one
// chord. Returns a Carbon OSStatus (0 = OK) and the hotkey's ref.
static int ltRegister(uint32_t id, uint32_t keycode, uint32_t mods, uintptr_t *refOut) {
	__block OSStatus s = noErr;
	onMain(^{
		if (ltHandler == NULL) {
			EventTypeSpec specs[2] = {
				{kEventClassKeyboard, kEventHotKeyPressed},
				{kEventClassKeyboard, kEventHotKeyReleased},
			};
			s = InstallEventHandler(GetApplicationEventTarget(),
			                        NewEventHandlerUPP(ltHotkeyHandler),
			                        2, specs, NULL, &ltHandler);
			if (s != noErr) return;
		}
		EventHotKeyID hkid = { .signature = LT_SIGNATURE, .id = id };
		EventHotKeyRef ref = NULL;
		s = RegisterEventHotKey(keycode, mods, hkid,
		                        GetApplicationEventTarget(), 0, &ref);
		if (s == noErr) *refOut = (uintptr_t)ref;
	});
	return (int)s;
}

static int ltUnregister(uintptr_t ref) {
	__block OSStatus s = noErr;
	onMain(^{ s = UnregisterEventHotKey((EventHotKeyRef)ref); });
	return (int)s;
}
*/
import "C"

import (
	"errors"
	"fmt"
	"strings"
	"sync"
)

// Carbon's "that chord is already taken" status (eventHotKeyExistsErr).
const errHotKeyExists = -9878

// Hotkey is one registered (or registerable) chord.
type Hotkey struct {
	mods []Modifier
	key  Key

	id  uint32  // our number for it, echoed back by Carbon in each event
	ref uintptr // Carbon's handle while registered, 0 otherwise

	downIn  chan<- Event
	downOut <-chan Event
	upIn    chan<- Event
	upOut   <-chan Event
}

// registry finds the Hotkey for an id when Carbon calls back. The mutex
// also makes sure an event can't race with Unregister.
var (
	mu       sync.Mutex
	nextID   uint32
	registry = map[uint32]*Hotkey{}
)

// New prepares a hotkey. Nothing is registered until Register.
func New(mods []Modifier, key Key) *Hotkey {
	hk := &Hotkey{mods: append([]Modifier(nil), mods...), key: key}
	hk.downIn, hk.downOut = newEventChan()
	hk.upIn, hk.upOut = newEventChan()
	return hk
}

// Register asks macOS to deliver this chord to us.
//
// Caution: macOS only refuses a chord that THIS process already registered.
// If another app (or a second copy of LucidType) holds the same chord, both
// registrations succeed and BOTH apps fire on every press (tested). So the
// Mac build needs its own single-instance guard; this error won't catch it.
func (hk *Hotkey) Register() error {
	mu.Lock()
	if hk.ref != 0 {
		mu.Unlock()
		return errors.New("hotkey: already registered")
	}
	nextID++
	id := nextID
	mu.Unlock()

	// Not holding mu here: ltRegister hops to the main thread, and the main
	// thread may be inside macHotkeyEvent waiting for mu.
	var ref C.uintptr_t
	st := C.ltRegister(C.uint32_t(id), C.uint32_t(hk.key), C.uint32_t(carbonMask(hk.mods)), &ref)
	switch {
	case st == errHotKeyExists:
		return fmt.Errorf("hotkey: %s is already registered in this process", hk)
	case st != 0:
		return fmt.Errorf("hotkey: RegisterEventHotKey(%s) failed: OSStatus %d", hk, int(st))
	}

	mu.Lock()
	hk.id, hk.ref = id, uintptr(ref)
	registry[id] = hk
	mu.Unlock()
	return nil
}

// Unregister releases the chord. The Keydown/Keyup channels stay usable, so
// the same Hotkey can be registered again later.
func (hk *Hotkey) Unregister() error {
	mu.Lock()
	ref, id := hk.ref, hk.id
	if ref == 0 {
		mu.Unlock()
		return errors.New("hotkey: not registered")
	}
	delete(registry, id) // from now on, late events for it are dropped
	hk.ref, hk.id = 0, 0
	mu.Unlock()

	if st := C.ltUnregister(C.uintptr_t(ref)); st != 0 {
		return fmt.Errorf("hotkey: UnregisterEventHotKey(%s) failed: OSStatus %d", hk, int(st))
	}
	return nil
}

// Keydown delivers one Event each time the chord is pressed.
func (hk *Hotkey) Keydown() <-chan Event { return hk.downOut }

// Keyup delivers one Event each time the chord is released.
func (hk *Hotkey) Keyup() <-chan Event { return hk.upOut }

// String shows the chord the way a person would type it: "Ctrl+Shift+`".
func (hk *Hotkey) String() string {
	parts := make([]string, 0, len(hk.mods)+1)
	for _, m := range hk.mods {
		parts = append(parts, m.String())
	}
	return strings.Join(append(parts, hk.key.String()), "+")
}

// macHotkeyEvent is called by the C handler, on the main thread, for every
// press/release of one of our chords. The sends below never block for long:
// each channel's helper goroutine is always ready to take the event.
//
//export macHotkeyEvent
func macHotkeyEvent(id C.uint32_t, down C.int) {
	mu.Lock()
	defer mu.Unlock()
	hk := registry[uint32(id)]
	if hk == nil {
		return // unregistered a moment ago
	}
	if down != 0 {
		hk.downIn <- Event{}
	} else {
		hk.upIn <- Event{}
	}
}
