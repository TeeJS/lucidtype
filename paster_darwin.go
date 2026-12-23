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
	"os"
	"path/filepath"
	"strings"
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
	if pasteIntoSelf() {
		return nil
	}
	if err := requireAccessibility(false); err != nil {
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

// Neither is built for the Mac yet: Cmd+V already works in its terminals.
const (
	canPasteWithShift = false
	canPressEnter     = false
)

func sendEnter() error { return nil }

// sendBackspace isn't built for the Mac yet.
func sendBackspace() error { return errors.New("not supported on the Mac") }

// sendCtrlC presses Cmd+C (copy) in the frontmost app. Same flag handling as
// sendCtrlV, so it can't turn into Ctrl+Cmd+C or a bare "c".
func sendCtrlC() error {
	if err := requireAccessibility(true); err != nil {
		return err
	}
	paste.SendCmdC()
	return nil
}

// pasteIntoSelf handles a paste into LucidType's own window (setup's Try-it
// box, the dictation window): it pastes inside the app, without a
// keystroke. macOS 27.3 drops our own synthetic Cmd+V into our own window
// unless LucidType holds the full grant (T.J. hit this in Try it), and no
// permission should be needed to type into ourselves anyway. Returns false
// if another app is in front.
func pasteIntoSelf() bool {
	if !paste.FrontmostApp().IsSelf() {
		return false
	}
	done := make(chan bool, 1)
	fyne.Do(func() {
		for _, w := range fyne.CurrentApp().Driver().AllWindows() {
			if sc, ok := w.Canvas().Focused().(fyne.Shortcutable); ok && w.Canvas().Focused() != nil {
				sc.TypedShortcut(&fyne.ShortcutPaste{Clipboard: fyne.CurrentApp().Clipboard()})
				done <- true
				return
			}
		}
		done <- false
	})
	select {
	case ok := <-done:
		if !ok {
			log.Print("paste: LucidType is in front but no text box has focus; nothing pasted")
		}
	case <-time.After(2 * time.Second):
		log.Print("paste: in-app paste timed out")
	}
	return true
}

var errNoAccessibility = errors.New("macOS hasn't allowed LucidType to type into other apps (Accessibility)")

var (
	axNoticeMu   sync.Mutex
	axNoticeLast = map[string]time.Time{} // per app: notices at most once a minute
	axPrompted   bool                     // asked macOS to list LucidType (once per run)
)

// noticeDue rate-limits a notice to once a minute per key (an app name), so
// a held hotkey doesn't flood.
func noticeDue(key string) bool {
	axNoticeMu.Lock()
	defer axNoticeMu.Unlock()
	if time.Since(axNoticeLast[key]) < time.Minute {
		return false
	}
	axNoticeLast[key] = time.Now()
	return true
}

// requireAccessibility decides whether LucidType may send Cmd+C / Cmd+V to
// the app in front. forCopy says which (for the wording).
//
//   - Full grant: yes.
//   - macOS 27.3 "Choose Apps" (T.J., 2026-12-09: the full "Override System
//     Protections" grant is far too much to ask; Choose Apps lets the user
//     pick the apps LucidType may type into): yes when the front app is on
//     the list. When it isn't, we still try (in case macOS's per-app check
//     is wrong; the keystroke is simply dropped if not allowed), and tell
//     the user how to add that app, and that the text is on the clipboard.
//   - Nothing granted: no. Say why and open the settings page.
func requireAccessibility(forCopy bool) error {
	perm := paste.KeystrokePermission()
	if perm == paste.Granted {
		return nil
	}
	front := paste.FrontmostApp()
	if perm == paste.ChosenAppsOnly {
		// Our own window (setup's Try-it box) is never on the user's list,
		// and needs no grant to type into; never nag about it.
		if front.IsSelf() || paste.CanControl(front) {
			return nil
		}
		log.Printf("paste: %q (%s) isn't on LucidType's Choose Apps list; trying anyway", front.Name, front.BundleID)
		if noticeDue(front.Name) {
			go showTrayNotice("Add "+appOrThis(front)+" to LucidType's apps", notListedHowTo(front, forCopy), true)
		}
		return nil
	}
	if !noticeDue("") {
		return errNoAccessibility
	}
	axNoticeMu.Lock()
	firstAsk := !axPrompted
	axPrompted = true
	axNoticeMu.Unlock()
	go showTrayNotice("LucidType can't paste yet", keystrokeHowTo(perm, false), true)
	if firstAsk && paste.CanPrompt() {
		log.Printf("paste: keystroke permission not granted (%s); asking macOS", paste.PermissionState())
		paste.RequestPostEvents()
	} else {
		log.Printf("paste: keystroke permission not granted (%s); opening System Settings", paste.PermissionState())
		paste.OpenAccessibilitySettings()
	}
	return errNoAccessibility
}

// appOrThis names an app for a notice ("this app" if macOS gave no name).
func appOrThis(a paste.App) string {
	if a.Name == "" {
		return "this app"
	}
	return a.Name
}

// openAddApps opens the page where the user adds apps to LucidType's list.
func openAddApps() {
	log.Printf("paste: opening the page to add apps (%s)", paste.PermissionState())
	paste.OpenAccessibilitySettings()
}

// moreAppsPath is where the user adds apps to LucidType's list later.
const moreAppsPath = "System Settings → Privacy & Security → System & App Protection Override → ⓘ next to LucidType"

// notListedHowTo explains a paste (or copy) into an app that isn't on
// LucidType's Choose Apps list.
func notListedHowTo(a paste.App, forCopy bool) string {
	name := appOrThis(a)
	if forCopy {
		return "LucidType may not be allowed to copy from " + name + ". To fix it, add " + name +
			" in " + moreAppsPath + ". Or copy the text yourself (⌘C) and use Clipboard only mode."
	}
	return "LucidType may not be allowed to paste into " + name + ". Your text is on the clipboard: press ⌘V. " +
		"To paste there automatically, add " + name + " in " + moreAppsPath + " and set it to \"At Any Time\"."
}

// keystrokeHowTo is what the user must do to let LucidType paste for them,
// for the current macOS and grant. numbered=true gives the setup window's
// step-by-step form; false gives the one-paragraph notice form.
func keystrokeHowTo(perm paste.Permission, numbered bool) string {
	if perm == paste.ChosenAppsOnly {
		return "To add more apps later, click \"Add apps…\" (also in Settings → General), then ⓘ next to LucidType, + and \"At Any Time\"."
	}
	if paste.CanPrompt() {
		return "Switch LucidType ON in System Settings → Privacy & Security → Accessibility, then try again."
	}
	where := appLocation()
	if numbered {
		return "On the System & App Protection Override page:\n" +
			"1. Click + below the list, then LucidType (under \"Recently Requested\"). " +
			"Not there? Click \"Choose App…\" and pick LucidType in " + where + ".\n" +
			"2. Click \"Choose Apps\". (Not \"Override System Protections\": that's control of everything.)\n" +
			"3. Add the apps you write in: TextEdit, Mail, Outlook, Teams, your browser…\n" +
			"4. Next to each app, change \"Ask First\" to \"At Any Time\", then click Done. (With Ask First, macOS asks at every paste, and one \"No\" blocks that app.)"
	}
	return "Your text is on the clipboard: press ⌘V. To let LucidType paste for you, in System Settings → " +
		"Privacy & Security → System & App Protection Override (opening it now): click +, pick LucidType, " +
		"click \"Choose Apps\", add the apps you write in and set each to \"At Any Time\"."
}

// appLocation names the folder LucidType.app is in, the way Finder's
// sidebar would, so the user can find it in the "+" file picker.
func appLocation() string {
	exe, err := os.Executable()
	if err != nil {
		return "Applications"
	}
	home, _ := os.UserHomeDir()
	if home != "" && strings.HasPrefix(exe, filepath.Join(home, "Applications")+"/") {
		return "the Applications folder inside your home folder"
	}
	return "Applications"
}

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
	choice  *widget.RadioGroup
	note    *widget.Label
	addApps *widget.Button // shortcut to the page where apps are added
}

func newPasteMethodUI(current Config) pasteMethodUI {
	u := pasteMethodUI{note: hint(""), addApps: widget.NewButton("Add apps LucidType can paste into…", openAddApps)}
	u.choice = widget.NewRadioGroup([]string{pasteForMe, pasteClipboard}, func(s string) {
		u.note.SetText(wrapText(pasteMethodNote(s), hintWidth))
		setShown(u.addApps, s == pasteForMe)
	})
	if current.PasteMethod == pasteMethodClipboard {
		u.choice.SetSelected(pasteClipboard)
	} else {
		u.choice.SetSelected(pasteForMe)
	}
	return u
}

func (u pasteMethodUI) objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{widget.NewLabel("Paste method:"), u.choice, u.note, u.addApps}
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
	return "(LucidType types ⌘C / ⌘V for you. That needs macOS's permission to control other apps, set once below.)"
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
