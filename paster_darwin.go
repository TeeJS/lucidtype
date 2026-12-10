//go:build darwin

// paster_darwin.go: the macOS half of paster.go. Same jobs as
// paster_windows.go, with Mac equivalents:
//
//	Windows                               macOS (internal/mac/paste)
//	OpenClipboard / Get/SetClipboardData  NSPasteboard
//	GetClipboardSequenceNumber            NSPasteboard changeCount
//	SendInput Ctrl+C / Ctrl+V             CGEventPost Cmd+C / Cmd+V
//	HWND of the foreground window         the frontmost app (PID)
//	(no grant needed)                     Accessibility permission
//
// Why Accessibility matters: macOS silently DROPS synthetic keystrokes from
// any app the user hasn't allowed under System Settings → Privacy & Security
// → Accessibility. No error, nothing happens, and the user just sees "no
// text". So before every Cmd+C / Cmd+V we check, and if it's missing we say
// so plainly and open that settings page.
package main

import (
	"errors"
	"log"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"

	"github.com/TeeJS/lucidtype/internal/mac/paste"
)

func readClipboardText() (string, bool)    { return paste.ReadText() }
func writeClipboardText(text string) error { return paste.WriteText(text) }
func emptyClipboard() error                { paste.Clear(); return nil }

// getClipboardSequenceNumber is NSPasteboard's changeCount: like the Win32
// sequence number, it goes up every time anything changes the clipboard.
func getClipboardSequenceNumber() uint32 { return uint32(paste.ChangeCount()) }

// sendCtrlV presses Cmd+V (the Mac paste key) in the frontmost app.
//
// Held hotkey modifiers can't leak in, so the Mac needs none of Windows'
// neutralize/restore dance: the event carries its own modifier flags
// (Command only), posted from a private event source at the session level.
// Tested with Ctrl and Ctrl+Shift physically held.
func sendCtrlV() error {
	if err := requireAccessibility(); err != nil {
		return err
	}
	paste.PasteCmdV()
	return nil
}

// sendCtrlVAfterRelease exists for Windows, where a paste right after a
// hotkey must wait for the user to let go of Ctrl (a race in borrowing the
// held Ctrl key). Cmd+V on the Mac sets its own flags, so there's no race to
// wait out.
func sendCtrlVAfterRelease() error { return sendCtrlV() }

// sendCtrlC presses Cmd+C (copy) in the frontmost app. Same flag handling as
// sendCtrlV, so it can't turn into Ctrl+Cmd+C or a bare "c".
func sendCtrlC() error {
	if err := requireAccessibility(); err != nil {
		return err
	}
	paste.SendCmdC()
	return nil
}

var errNoAccessibility = errors.New("macOS hasn't allowed LucidType to type into other apps (Accessibility)")

var (
	axNoticeMu   sync.Mutex
	axNoticeLast time.Time
	axPrompted   bool // asked macOS to list LucidType (once per run)
)

// requireAccessibility returns nil if LucidType may send keystrokes. If not,
// it tells the user why nothing happened and gets them to the switch.
//
// The first time in a run, it asks macOS itself (CGRequestPostEventAccess).
// That shows Apple's own dialog AND adds LucidType to the list, switched off.
// (The AX prompt option, tried first, showed nothing on macOS 27.) Only opening the settings page,
// as we did at first, leaves LucidType out of the list entirely, so the user
// had to find it with "+". After that, a repeat opens the page directly.
// Either way, at most once a minute so a held hotkey doesn't flood.
func requireAccessibility() error {
	if paste.CanPostEvents() {
		return nil
	}
	axNoticeMu.Lock()
	show := time.Since(axNoticeLast) > time.Minute
	if show {
		axNoticeLast = time.Now()
	}
	firstAsk := show && !axPrompted
	if firstAsk {
		axPrompted = true
	}
	axNoticeMu.Unlock()
	if show {
		go showTrayNotice("LucidType can't paste yet", axNoticeText, true)
		if firstAsk {
			log.Printf("paste: keystroke permission not granted (%s); asking macOS", paste.PermissionState())
			paste.RequestPostEvents()
			log.Printf("paste: after asking: %s", paste.PermissionState())
		} else {
			log.Print("paste: Accessibility not granted; opening System Settings")
			paste.OpenAccessibilitySettings()
		}
	}
	return errNoAccessibility
}

// axNoticeText names the setting both ways: macOS 27 retitled the
// Accessibility list "System & App Protection Override".
const axNoticeText = "Switch LucidType ON in System Settings → Privacy & Security → Accessibility " +
	"(\"System & App Protection Override\" on newer macOS), then try again."

// sourceApp is where the user was working when a flow started: on macOS,
// the frontmost app. (paster_windows.go keeps an HWND instead.)
type sourceApp struct{ app paste.App }

// captureSourceApp records the app the user is in right now.
func captureSourceApp() sourceApp { return sourceApp{paste.FrontmostApp()} }

// handBackFocus runs on Apply while the review window is still open (on the
// main thread), just before it closes. It asks macOS to make the source app
// active again. It must happen HERE, not after the close: since macOS 14 an
// app can only pass activation on while it's the active app itself; once
// our window is gone macOS picks some other app (the spike saw the
// notification center become frontmost) and our request is refused.
func handBackFocus(src sourceApp) {
	if src.app.PID == 0 || src.app.IsSelf() {
		return
	}
	if !paste.Activate(src.app) {
		log.Printf("focus: activating %q was refused", src.app.Name)
	}
}

// restoreSourceApp runs after the window has closed, off the main thread:
// it waits until the source app is really frontmost, so the Cmd+V that
// follows lands there. A dictation flow without a review window (nothing to
// hand focus back from) asks for the activation here instead.
func restoreSourceApp(src sourceApp) {
	if src.app.PID == 0 || src.app.IsSelf() {
		return
	}
	if paste.FrontmostApp().PID != src.app.PID {
		paste.Activate(src.app)
	}
	if !paste.WaitFrontmost(src.app, time.Second) {
		log.Printf("focus: %q isn't frontmost (it's %q); pasting anyway", src.app.Name, paste.FrontmostApp().Name)
	}
}

// ---- Clipboard-only mode (T.J., 2026-12-09) ----
//
// Pasting for the user means posting a Cmd+V keystroke, which macOS only
// allows after the user grants LucidType the keystroke permission
// (Accessibility, "System & App Protection Override" on macOS 27). Some
// people won't grant that, so they can choose clipboard-only instead: no
// keystrokes at all. Dictation and Apply put the text on the clipboard and
// say "press Cmd+V"; cleanup/rewrite use what the user copied themselves.

// clipboardOnly reports whether the user chose clipboard-only mode.
func clipboardOnly() bool { return currentConfig().PasteMethod == pasteMethodClipboard }

// noticeClipboardReady tells the user their text is waiting on the clipboard.
func noticeClipboardReady() {
	go showTrayNotice("Ready to paste", "Your text is on the clipboard. Press ⌘V to paste it.", false)
}

const (
	pasteForMe     = "Paste for me"
	pasteClipboard = "Clipboard only (press ⌘V yourself)"
)

// pasteMethodUI is the Settings > General "Paste method" choice.
type pasteMethodUI struct {
	choice *widget.RadioGroup
	note   *widget.Label
}

func newPasteMethodUI(current Config) pasteMethodUI {
	u := pasteMethodUI{note: hint("")}
	u.choice = widget.NewRadioGroup([]string{pasteForMe, pasteClipboard}, func(s string) {
		u.note.SetText(wrapText(pasteMethodNote(s), hintWidth))
	})
	if current.PasteMethod == pasteMethodClipboard {
		u.choice.SetSelected(pasteClipboard)
	} else {
		u.choice.SetSelected(pasteForMe)
	}
	return u
}

func (u pasteMethodUI) objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{widget.NewLabel("Paste method:"), u.choice, u.note}
}

func (u pasteMethodUI) apply(c *Config) { c.PasteMethod = pasteMethodValue(u.choice.Selected) }

func pasteMethodValue(choice string) string {
	if choice == pasteClipboard {
		return pasteMethodClipboard
	}
	return ""
}

func pasteMethodNote(choice string) string {
	if choice == pasteClipboard {
		return "(No permission needed. Dictation and Apply put the text on the clipboard; press ⌘V to paste. " +
			"For cleanup or rewrite, copy the text with ⌘C first, then press the hotkey.)"
	}
	return "(LucidType types ⌘C / ⌘V for you. macOS asks once for permission to send keystrokes.)"
}

// tryItPasteNote is the setup Try-it step's extra line in clipboard-only
// mode, where nothing is typed for you.
func tryItPasteNote() string {
	if !clipboardOnly() {
		return ""
	}
	return "Clipboard only: when you let go, your words go on the clipboard. " +
		"Click in the box and press ⌘V to paste them."
}
