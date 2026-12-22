//go:build linux

// paster_linux.go: the clipboard and the Ctrl+C / Ctrl+V keystrokes on
// Linux.
//
//   - Clipboard: read and written in-process over Wayland's data-control
//     protocol (golang.design/x/clipboard), which works for a background
//     app. Nothing is started or shelled out to.
//   - Keystrokes: a virtual keyboard through /dev/uinput (internal/linux/
//     uinput). Wayland has no other way for an app to press keys.
//
// Wayland also doesn't let an app see or switch the focused window, so
// "the app you were typing in" is simply whichever window has focus when
// the keys are pressed.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"golang.design/x/clipboard"

	"github.com/TeeJS/lucidtype/internal/linux/uinput"
)

// ---- clipboard ----

var (
	clipOnce sync.Once
	clipErr  error
	clipSeq  atomic.Uint32 // bumped on every clipboard change we see or make
)

// clipboardReady connects to the clipboard once and starts counting
// changes (the stand-in for Windows' clipboard sequence number).
func clipboardReady() error {
	clipOnce.Do(func() {
		if clipErr = clipboard.Init(); clipErr != nil {
			log.Printf("clipboard: %v", clipErr)
			return
		}
		go func() {
			for range clipboard.Watch(context.Background()) {
				clipSeq.Add(1)
			}
		}()
	})
	return clipErr
}

const clipTimeout = 2 * time.Second

func readClipboardText() (string, bool) {
	if clipboardReady() != nil {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), clipTimeout)
	defer cancel()
	b, err := clipboard.Read(ctx, clipboard.FmtText)
	if err != nil {
		return "", false
	}
	return string(b), true
}

func writeClipboardText(text string) error {
	if err := clipboardReady(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), clipTimeout)
	defer cancel()
	if _, err := clipboard.Write(ctx, clipboard.FmtText, []byte(text)); err != nil {
		return err
	}
	clipSeq.Add(1)
	return nil
}

func emptyClipboard() error { return writeClipboardText("") }

func getClipboardSequenceNumber() uint32 {
	clipboardReady()
	return clipSeq.Load()
}

// ---- keystrokes ----

var (
	kbMu  sync.Mutex
	kb    *uinput.Keyboard
	kbErr error
	kbAt  time.Time
)

// keyboard returns the virtual keyboard, creating it on first use. A
// failure is remembered for a few seconds so a held hotkey doesn't retry
// in a tight loop, then tried again (the user may have fixed the access).
func keyboard() (*uinput.Keyboard, error) {
	kbMu.Lock()
	defer kbMu.Unlock()
	if kb != nil {
		return kb, nil
	}
	if kbErr != nil && time.Since(kbAt) < 5*time.Second {
		return nil, kbErr
	}
	kb, kbErr = uinput.Open("LucidType virtual keyboard")
	kbAt = time.Now()
	if kbErr != nil {
		log.Printf("paste: %v", kbErr)
		kbErr = explainKeyboardError(kbErr)
	}
	return kb, kbErr
}

// errNoTyping is what the user is told when LucidType can't press keys.
var errNoTyping = errors.New("Linux hasn't allowed LucidType to type into other apps (no access to /dev/uinput)")

func explainKeyboardError(err error) error {
	if errors.Is(err, uinput.ErrNoAccess) || errors.Is(err, uinput.ErrMissing) {
		return errNoTyping
	}
	return fmt.Errorf("LucidType couldn't create its virtual keyboard: %w", err)
}

func init() {
	if testing.Testing() {
		return
	}
	go keyboard() // create it early: the desktop needs a moment to accept a new keyboard
}

func sendCtrlV() error {
	k, err := keyboard()
	if err != nil {
		return err
	}
	if currentConfig().PasteWithShift {
		return k.Chord(uinput.KeyLeftCtrl, uinput.KeyLeftShift, uinput.KeyV)
	}
	return k.Chord(uinput.KeyLeftCtrl, uinput.KeyV)
}

// canPasteWithShift and canPressEnter: the settings that need these keys.
const (
	canPasteWithShift = true
	canPressEnter     = true
)

// sendBackspace deletes one character. The hotkey may still be held; on
// Wayland LucidType can't lift its keys.
func sendBackspace() error {
	k, err := keyboard()
	if err != nil {
		return err
	}
	return k.Chord(uinput.KeyBackspace)
}

// sendEnter presses Enter once the hotkey's own keys are up again.
func sendEnter() error {
	k, err := keyboard()
	if err != nil {
		return err
	}
	waitHotkeysReleased(3 * time.Second)
	return k.Chord(uinput.KeyEnter)
}

// sendCtrlVAfterRelease pastes after a short pause, so the hotkey's own
// modifier keys (which LucidType can't watch on Wayland) are up again.
func sendCtrlVAfterRelease() error {
	waitHotkeysReleased(3 * time.Second)
	return sendCtrlV()
}

// readSelectedText returns the text that is selected right now. On Linux
// an app publishes its selection as soon as text is highlighted (the
// "primary selection", the one the middle mouse button pastes), so it can
// be read without pressing any key.
func readSelectedText() (string, bool) {
	if clipboardReady() != nil {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	b, err := clipboard.Read(ctx, clipboard.FmtText, clipboard.FromPrimary())
	if err != nil || strings.TrimSpace(string(b)) == "" {
		return "", false
	}
	return string(b), true
}

// sendCtrlC gets the selected text onto the clipboard.
//
// First choice: read the selection directly and put it on the clipboard,
// with no keystroke. A pressed Ctrl+C goes wrong while the user's fingers
// are still on the hotkey: the app sees Ctrl+Shift+C, which copies nothing
// (and opens the inspector in a browser). Only if the app publishes no
// selection does LucidType press Ctrl+C, after the hotkey is released.
func sendCtrlC() error {
	if text, ok := readSelectedText(); ok {
		log.Printf("copy: took the selected text directly (%d chars)", len(text))
		return writeClipboardText(text)
	}
	log.Print("copy: the app published no selection; pressing Ctrl+C instead")
	k, err := keyboard()
	if err != nil {
		return err
	}
	waitHotkeysReleased(3 * time.Second)
	before, _ := readClipboardText()
	seq := clipSeq.Load()
	if err := k.Chord(uinput.KeyLeftCtrl, uinput.KeyC); err != nil {
		return err
	}
	// Don't rely on the clipboard watcher alone to notice the copy: if the
	// text itself changed, count that as a change too.
	go func() {
		for i := 0; i < 60 && clipSeq.Load() == seq; i++ {
			time.Sleep(20 * time.Millisecond)
			if now, ok := readClipboardText(); ok && now != before {
				clipSeq.CompareAndSwap(seq, seq+1)
				return
			}
		}
	}()
	return nil
}

// ---- the app the user was in ----

// sourceApp: Wayland doesn't tell an app which window had focus, and
// doesn't let it give focus back. When LucidType's own window closes, the
// desktop returns focus to the window before it.
type sourceApp struct{}

func captureSourceApp() sourceApp { return sourceApp{} }
func handBackFocus(sourceApp)     {}

// restoreSourceApp waits for the desktop to hand focus back after
// LucidType's window closed.
func restoreSourceApp(sourceApp) { time.Sleep(200 * time.Millisecond) }

// ---- clipboard-only mode ----

// clipboardOnly reports whether the user chose clipboard-only mode: no
// keystrokes at all (the way out when /dev/uinput isn't available).
func clipboardOnly() bool { return currentConfig().PasteMethod == pasteMethodClipboard }

func noticeClipboardReady() {
	go showTrayNotice("Ready to paste", "Your text is on the clipboard. Press Ctrl+V to paste it.", false)
}

// pasteMethodUI is the Settings "Paste method" choice; none on Linux yet.
type pasteMethodUI struct{}

func newPasteMethodUI(Config) pasteMethodUI        { return pasteMethodUI{} }
func (pasteMethodUI) objects() []fyne.CanvasObject { return nil }
func (pasteMethodUI) apply(*Config)                {}

func tryItPasteNote() string {
	if !clipboardOnly() {
		return ""
	}
	return "Clipboard only: when you let go, your words go on the clipboard. Press Ctrl+V to paste them."
}
