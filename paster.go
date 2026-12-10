// paster.go: write transcribed text into whatever window has focus, by
// staging the text on the clipboard and synthesizing Ctrl+V.
//
// Why clipboard-then-Ctrl+V instead of typing characters one at a time via
// SendInput per character:
//
//   1. It's an order of magnitude faster — pasting a 50-word transcript
//      finishes in microseconds; typing it character-by-character lands
//      one keystroke per ~10ms, taking a couple of seconds visibly.
//   2. EDR (FortiEDR in our case) flags rapid synthetic keystroke streams
//      as keylogger-adjacent behavior. A single Ctrl+V looks the same as
//      a human pasting — virtually no EDR alerts on Ctrl+V alone.
//   3. Most applications handle paste from clipboard far more reliably
//      than they handle synthetic per-character input (the latter trips
//      up rich-text editors, web inputs with autocomplete, etc.).
//
// The trade is that we have to touch the user's clipboard. By default we
// leave the transcript on it (the reliable choice — see Paste for why).
// Optionally (the RestoreClipboard config option) we save the prior clipboard
// text first and put it back after pasting. Non-text clipboard contents
// (images, files) aren't preserved either way — enumerating all clipboard
// formats isn't worth the complexity for a dictation tool. Documented limitation.
//
// Win32 surface this file touches:
//   user32!OpenClipboard, CloseClipboard, EmptyClipboard
//   user32!GetClipboardData, SetClipboardData, IsClipboardFormatAvailable
//   user32!SendInput
//   kernel32!GlobalAlloc, GlobalLock, GlobalUnlock
//
// All clipboard data lives in HGLOBAL handles allocated with GMEM_MOVEABLE;
// SetClipboardData transfers ownership of those handles to the OS, so we
// must NOT free them ourselves after a successful Set.

package main

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Win32 DLLs and procs. NewLazySystemDLL defers loading until first use,
// which keeps startup time fast and panics later if a DLL ever moves
// (effectively never, but defensive coding is cheap here).
var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procOpenClipboard       = user32.NewProc("OpenClipboard")
	procCloseClipboard      = user32.NewProc("CloseClipboard")
	procEmptyClipboard      = user32.NewProc("EmptyClipboard")
	procGetClipboardData    = user32.NewProc("GetClipboardData")
	procSetClipboardData    = user32.NewProc("SetClipboardData")
	procIsClipboardFmtAvail = user32.NewProc("IsClipboardFormatAvailable")
	procSendInput           = user32.NewProc("SendInput")
	procGetAsyncKeyState    = user32.NewProc("GetAsyncKeyState")
	procGetClipboardSeqNum  = user32.NewProc("GetClipboardSequenceNumber")
	procGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procGetWindowThreadPID  = user32.NewProc("GetWindowThreadProcessId")
	procAttachThreadInput   = user32.NewProc("AttachThreadInput")
	procSetWindowPos        = user32.NewProc("SetWindowPos")

	procGlobalAlloc        = kernel32.NewProc("GlobalAlloc")
	procGlobalLock         = kernel32.NewProc("GlobalLock")
	procGlobalUnlock       = kernel32.NewProc("GlobalUnlock")
	procGlobalFree         = kernel32.NewProc("GlobalFree")
	procGetCurrentThreadID = kernel32.NewProc("GetCurrentThreadId")
)

// Win32 constants used below. Lowercase first letter = package-private.
// Values are from <winuser.h> / <wingdi.h>.
const (
	cfUnicodeText  uintptr = 13     // Clipboard format: UTF-16LE NUL-terminated
	gmemMoveable   uintptr = 0x0002 // GlobalAlloc flag: clipboard requires this
	inputKeyboard  uint32  = 1      // INPUT.type for a keyboard event
	keyeventfKeyup uint32  = 0x0002 // KEYBDINPUT.dwFlags: release vs. press
	vkControl      uint16  = 0x11   // Virtual-key code for Ctrl (either L/R)
	vkV            uint16  = 0x56   // Virtual-key code for the V key
	vkC            uint16  = 0x43   // Virtual-key code for the C key

	// Modifier virtual-key codes we may need to neutralize during a paste.
	// When a non-Ctrl modifier is part of the push-to-talk chord, it's
	// physically held while we inject Ctrl+V — see sendCtrlV for why these
	// matter. VK_SHIFT/VK_MENU cover both the left and right physical keys;
	// the Windows key has no combined code, so we track L and R separately.
	vkShift uint16 = 0x10 // VK_SHIFT (either L/R)
	vkMenu  uint16 = 0x12 // VK_MENU = Alt (either L/R)
	vkLWin  uint16 = 0x5B // VK_LWIN (left Windows key)
	vkRWin  uint16 = 0x5C // VK_RWIN (right Windows key)
)

// keyboardInput mirrors the Win32 INPUT struct (with the keyboard variant
// of its inner union filled in). Total size on x86_64 must be 40 bytes to
// match the C definition — that's INPUT.type (4) + 4 padding bytes + the
// 32-byte union (sized by MOUSEINPUT, which is larger than KEYBDINPUT).
//
// We let Go's struct alignment rules insert one of those padding regions
// implicitly (between Time and ExtraInfo, since uintptr forces 8-byte
// alignment); the two explicit padding fields cover the rest.
//
// If this struct's sizeof ever drifts from 40 on x86_64, SendInput will
// silently consume garbage from beyond our slice — guard with a runtime
// check at startup if you ever distrust the layout.
type keyboardInput struct {
	Type      uint32
	_         uint32 // explicit pad: align union to 8-byte boundary
	Vk        uint16
	Scan      uint16
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
	_         [8]byte // tail pad: match MOUSEINPUT's 32-byte union size
}

// Paste places text on the clipboard and sends Ctrl+V to whatever window has
// keyboard focus. By default it then LEAVES the transcript on the clipboard;
// only if the RestoreClipboard config option is on does it put the user's
// prior clipboard text back afterward.
//
// Why default to not restoring: restoring means "write transcript → paste →
// write the old text back," and on machines with clipboard-monitoring/DLP
// software (or any slow clipboard handoff) that final write can race the
// target app's paste — so the OLD clipboard lands instead of the transcript.
// We confirmed exactly that on a corporate machine. Leaving the transcript on
// the clipboard sidesteps the race completely, at the cost of clobbering
// whatever the user had copied. Restoring is opt-in for fast machines where
// preserving the clipboard matters more than the small risk.
//
// Errors are reported but the function makes best-effort progress.
func Paste(text string) error {
	if text == "" {
		return nil // nothing to paste
	}

	restore := currentConfig().RestoreClipboard

	// Only snapshot the old clipboard if we actually intend to put it back.
	var saved string
	var savedOK bool
	if restore {
		saved, savedOK = readClipboardText()
	}

	// Put our text on the clipboard.
	if err := writeClipboardText(text); err != nil {
		return fmt.Errorf("set clipboard: %w", err)
	}

	// Synthesize Ctrl+V. The target app pastes from the clipboard exactly as
	// if the user had pressed Ctrl+V themselves.
	if err := sendCtrlV(); err != nil {
		return fmt.Errorf("send Ctrl+V: %w", err)
	}

	if !restore {
		// Reliable path: leave the transcript on the clipboard and return.
		// We never change the clipboard out from under the target, so there's
		// nothing for its paste to race against.
		return nil
	}

	// Restore path: give the target a moment to consume the paste before we
	// overwrite the clipboard with the saved text. This sleep is the race
	// window the default path avoids entirely.
	time.Sleep(80 * time.Millisecond)
	if savedOK {
		if err := writeClipboardText(saved); err != nil {
			return fmt.Errorf("restore clipboard: %w", err)
		}
	} else {
		_ = emptyClipboard()
	}
	return nil
}

// readClipboardText returns the current clipboard contents as a Go string,
// or ("", false) if the clipboard has no CF_UNICODETEXT data (or we
// couldn't open the clipboard).
func readClipboardText() (string, bool) {
	// IsClipboardFormatAvailable doesn't require OpenClipboard — fast
	// pre-check to avoid the more expensive open/close cycle if there's
	// no text on the clipboard.
	r, _, _ := procIsClipboardFmtAvail.Call(cfUnicodeText)
	if r == 0 {
		return "", false
	}
	if err := openClipboard(); err != nil {
		return "", false
	}
	defer closeClipboard()

	handle, _, _ := procGetClipboardData.Call(cfUnicodeText)
	if handle == 0 {
		return "", false
	}
	ptr, _, _ := procGlobalLock.Call(handle)
	if ptr == 0 {
		return "", false
	}
	defer procGlobalUnlock.Call(handle)

	// CF_UNICODETEXT data is UTF-16LE NUL-terminated.
	// windows.UTF16PtrToString walks until the NUL and decodes.
	s := windows.UTF16PtrToString((*uint16)(unsafe.Pointer(ptr)))
	return s, true
}

// readClipboardTextWait is readClipboardText with a short retry, for the
// moment right after a copy.
//
// Why: the clipboard's sequence number ticks over when the copying app
// calls EmptyClipboard, BEFORE it has put its text on. Our copy check
// (waitClipboardChanged) can therefore see "changed" while the text isn't
// there yet, or while the app still has the clipboard open. Measured on
// Windows 11 Notepad: an immediate read failed 7 times out of 9. So keep
// retrying for up to `timeout` until real, non-blank text appears.
func readClipboardTextWait(timeout time.Duration) (string, bool) {
	deadline := time.Now().Add(timeout)
	for {
		if s, ok := readClipboardText(); ok && strings.TrimSpace(s) != "" {
			return s, true
		}
		if time.Now().After(deadline) {
			return "", false
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// writeClipboardText replaces the clipboard contents with text. It empties
// the clipboard first (mandatory per the Win32 docs), then allocates a
// global memory block, copies the UTF-16 representation of text into it,
// and hands ownership to the clipboard.
func writeClipboardText(text string) error {
	utf16, err := windows.UTF16FromString(text) // returns NUL-terminated slice
	if err != nil {
		return fmt.Errorf("UTF16FromString: %w", err)
	}
	sizeBytes := uintptr(len(utf16)) * 2 // 2 bytes per uint16

	if err := openClipboard(); err != nil {
		return err
	}
	defer closeClipboard()

	r, _, _ := procEmptyClipboard.Call()
	if r == 0 {
		return errors.New("EmptyClipboard failed")
	}

	// GlobalAlloc with GMEM_MOVEABLE is required for clipboard handles.
	hMem, _, _ := procGlobalAlloc.Call(gmemMoveable, sizeBytes)
	if hMem == 0 {
		return errors.New("GlobalAlloc failed")
	}
	// Lock to get a writable pointer, copy the UTF-16 bytes in, unlock.
	dst, _, _ := procGlobalLock.Call(hMem)
	if dst == 0 {
		return errors.New("GlobalLock failed")
	}
	// Build a destination byte slice over the locked memory and memcpy.
	dstSlice := unsafe.Slice((*byte)(unsafe.Pointer(dst)), sizeBytes)
	srcBytes := unsafe.Slice((*byte)(unsafe.Pointer(&utf16[0])), sizeBytes)
	copy(dstSlice, srcBytes)
	procGlobalUnlock.Call(hMem)

	// SetClipboardData takes ownership of hMem on success. On failure we'd
	// need to free it ourselves — keep that branch honest.
	r, _, _ = procSetClipboardData.Call(cfUnicodeText, hMem)
	if r == 0 {
		// Failure: ownership did NOT transfer to the clipboard, so the
		// HGLOBAL is still ours and would leak if we just returned. Free it.
		// GlobalFree returns NULL on success; we're bailing regardless, so
		// this is best-effort and we don't inspect the result.
		procGlobalFree.Call(hMem)
		return errors.New("SetClipboardData failed")
	}
	return nil
}

// emptyClipboard wraps OpenClipboard + EmptyClipboard + CloseClipboard
// for the case where we want to leave the clipboard blank (no prior text
// to restore).
func emptyClipboard() error {
	if err := openClipboard(); err != nil {
		return err
	}
	defer closeClipboard()
	r, _, _ := procEmptyClipboard.Call()
	if r == 0 {
		return errors.New("EmptyClipboard failed")
	}
	return nil
}

// getClipboardSequenceNumber returns Win32's clipboard sequence number, a
// counter the OS bumps every time the clipboard contents change (by any
// process). It requires no OpenClipboard call. Cleanup mode uses it to confirm
// that a synthetic Ctrl+C actually copied something before trusting what it
// reads back — guarding against the race where we'd otherwise read stale
// clipboard contents and clean the wrong text. See cleanup.go.
func getClipboardSequenceNumber() uint32 {
	r, _, _ := procGetClipboardSeqNum.Call()
	return uint32(r)
}

// getForegroundWindow returns the handle (HWND) of the window that currently
// has the foreground / keyboard focus. The cleanup/rewrite flow captures this
// BEFORE showing the review window, so it can hand focus back to the source
// app on Apply (the review window steals focus while it's open).
func getForegroundWindow() uintptr {
	hwnd, _, _ := procGetForegroundWindow.Call()
	return hwnd
}

// setForegroundWindow brings hwnd back to the foreground (and gives it keyboard
// focus). Returns true on success. We call this after the review window closes
// so the subsequent Ctrl+V lands in the original app. Windows' foreground-lock
// rules allow it here because our own process owned the foreground (the review
// window) right up until it closed.
func setForegroundWindow(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	r, _, _ := procSetForegroundWindow.Call(hwnd)
	return r != 0
}

// forceForeground brings hwnd to the foreground even when our process is NOT
// the current foreground process — which is exactly the case when a global
// hotkey just fired (the app the user is in stays foreground). Windows'
// foreground-lock normally refuses SetForegroundWindow from a background
// process, so we briefly attach our thread's input to the current foreground
// window's thread (which grants the foreground right), set the window, then
// detach. Used to pop the review window to the front on open.
func forceForeground(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	fg := getForegroundWindow()
	if fg == hwnd {
		return
	}
	myThread, _, _ := procGetCurrentThreadID.Call()
	var fgThread uintptr
	if fg != 0 {
		fgThread, _, _ = procGetWindowThreadPID.Call(fg, 0) // 0 = don't want the PID
	}
	if fgThread != 0 && fgThread != myThread {
		procAttachThreadInput.Call(myThread, fgThread, 1)
		procSetForegroundWindow.Call(hwnd)
		procAttachThreadInput.Call(myThread, fgThread, 0)
	} else {
		procSetForegroundWindow.Call(hwnd)
	}
}

// bringToFront forces hwnd to the TOP of the z-order (drawn in front of other
// windows) by briefly toggling it topmost, then releasing topmost. Z-order
// changes — unlike SetForegroundWindow — don't require foreground rights, so
// this works even when our process isn't the foreground one (the case right
// after a global hotkey). Pair it with forceForeground for keyboard focus.
func bringToFront(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	const (
		swpNoSize     = 0x0001
		swpNoMove     = 0x0002
		swpShowWindow = 0x0040
	)
	hwndTopmost := ^uintptr(0)       // (HWND)-1
	hwndNoTopmost := ^uintptr(0) - 1 // (HWND)-2
	flags := uintptr(swpNoMove | swpNoSize | swpShowWindow)
	procSetWindowPos.Call(hwnd, hwndTopmost, 0, 0, 0, 0, flags)
	procSetWindowPos.Call(hwnd, hwndNoTopmost, 0, 0, 0, 0, flags)
}

// openClipboard retries OpenClipboard a handful of times. Win32's clipboard
// has system-wide single-writer semantics — if another process is in the
// middle of an open/close cycle (very common, ~milliseconds), we'll fail
// transiently. A short retry loop almost always succeeds.
func openClipboard() error {
	for i := 0; i < 5; i++ {
		r, _, _ := procOpenClipboard.Call(0) // 0 = no owner window
		if r != 0 {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return errors.New("OpenClipboard failed after 5 attempts")
}

func closeClipboard() {
	procCloseClipboard.Call()
}

// sendCtrlV (paste) and sendCtrlC (copy) are thin wrappers; the careful chord
// logic lives once in sendCtrlChord below. sendCtrlC is what cleanup mode uses
// to copy the user's selection, and it needs the neutralization just as much
// as paste does — its own trigger chord (Ctrl+Shift+`) holds Shift, which
// would otherwise turn the copy into Ctrl+Shift+C.
func sendCtrlV() error { return sendCtrlChord(vkV) }
func sendCtrlC() error {
	waitModifiersReleased(chordReleaseWait)
	return sendCtrlChord(vkC)
}

// sendCtrlVAfterRelease is sendCtrlV for one-shot pastes that follow a
// keypress the user is in the middle of releasing (the review window's
// Ctrl+Enter, the dictate window's finish chord). Streaming dictation keeps
// plain sendCtrlV, because there the user is DELIBERATELY still holding
// the push-to-talk chord.
func sendCtrlVAfterRelease() error {
	waitModifiersReleased(chordReleaseWait)
	return sendCtrlV()
}

// chordReleaseWait caps how long we wait for the user to let go of the
// hotkey before copying/pasting anyway. A normal key release takes
// ~100-250 ms; one second covers a slow hand without feeling stuck.
const chordReleaseWait = time.Second

// waitModifiersReleased blocks until Ctrl, Shift, Alt and Win are all up,
// or until timeout. It exists because of a race in sendCtrlChord.
//
// The race: sendCtrlChord checks whether Ctrl is held and, if it is,
// "borrows" the user's Ctrl instead of pressing its own. If the user lets
// go of Ctrl in the microseconds between that check and the injected key,
// the target app receives a bare "c" or "v", and typing a letter over a
// selection REPLACES it. (Found while testing the Fyne rebuild; the same
// bug is in v0.1.0.)
//
// For copy (cleanup/rewrite) and one-shot pastes, nobody needs the chord
// held, so we simply wait until the keyboard is quiet. Then sendCtrlChord
// sees Ctrl up and presses and releases its own, and there's no race left.
// We poll GetAsyncKeyState every 10 ms; no hooks, nothing EDR-unfriendly.
func waitModifiersReleased(timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for {
		if !isKeyDown(vkControl) && !isKeyDown(vkShift) && !isKeyDown(vkMenu) &&
			!isKeyDown(vkLWin) && !isKeyDown(vkRWin) {
			return
		}
		if time.Now().After(deadline) {
			log.Printf("paste: modifiers still held after %v; sending anyway", timeout)
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// sendCtrlChord synthesizes a clean Ctrl+<key> (Ctrl+V for paste, Ctrl+C for
// copy) into the focused window, taking care that the keystrokes the target
// actually receives are *exactly* Ctrl+<key> — no more, no less — even when a
// chord with extra modifiers (dictation's push-to-talk hold, or cleanup's
// Ctrl+Shift+`) is physically held down at that instant.
//
// The problem this solves:
//
// In streaming mode this runs WHILE the user holds the hotkey chord (a
// chunk pastes the moment they pause, before they release the key). Any
// modifier in that chord — Ctrl, Alt, Shift, Win — is physically down at
// that instant. If we just blast Ctrl-down…V…Ctrl-up, the held chord
// modifiers ride along: a held Alt turns our paste into Ctrl+Alt+V, a
// held Shift into Ctrl+Shift+V (paste-special in many apps), and so on.
// Only the default Ctrl+` chord happened to work, because its sole
// modifier (Ctrl) is the one Ctrl+V wants anyway.
//
// The fix — neutralize, paste, restore, all in ONE SendInput batch:
//
//  1. Read the live hardware state of Shift/Alt/Win via GetAsyncKeyState.
//  2. Inject key-UP for any of them that's held, so they don't taint the V.
//  3. Make sure Ctrl is down: reuse the user's held Ctrl if present
//     (cheaper, and it never disturbs the hotkey), otherwise inject it.
//  4. V-down, V-up — the actual paste.
//  5. Release Ctrl only if WE pressed it in step 3.
//  6. Re-press (key-down) every modifier we lifted in step 2, so the
//     chord is left exactly as the user is still physically holding it.
//
// Why one batch matters: SendInput delivers its whole array without other
// keyboard input interleaving, so the modifiers are "lifted" only for the
// sub-millisecond span of the call. That closes the window the original
// single-modifier version worried about (a backtick auto-repeat leaking
// through to the focused window while a chord modifier is momentarily up).
// Windows posts WM_HOTKEY on key-down of the chord's MAIN key (not on
// modifier transitions while that key is held), so re-pressing a modifier
// here doesn't spawn a spurious hotkey event.
//
// SendInput's signature:
//
//	UINT SendInput(UINT cInputs, LPINPUT pInputs, int cbSize);
//
// cbSize is the per-event size; we pass sizeof(keyboardInput) which must
// equal sizeof(INPUT) on x64 (40 bytes).
func sendCtrlChord(vk uint16) error {
	// The modifiers that would corrupt a clean Ctrl+<vk> if they rode along.
	// Order is stable; we restore in reverse at the end.
	neutralize := []uint16{vkShift, vkMenu, vkLWin, vkRWin}

	// Snapshot which of them the user is physically holding right now.
	held := make([]bool, len(neutralize))
	for i, vk := range neutralize {
		held[i] = isKeyDown(vk)
	}
	ctrlHeld := isKeyDown(vkControl)

	// Build the single atomic sequence described in the doc comment.
	seq := make([]keyboardInput, 0, 8)

	// (2) Lift held chord modifiers so the V lands clean.
	for i, vk := range neutralize {
		if held[i] {
			seq = append(seq, keyboardInput{Type: inputKeyboard, Vk: vk, Flags: keyeventfKeyup})
		}
	}
	// (3) Ensure Ctrl is down — borrow the user's if they're already on it.
	if !ctrlHeld {
		seq = append(seq, keyboardInput{Type: inputKeyboard, Vk: vkControl})
	}
	// (4) The key press itself (V = paste, C = copy).
	seq = append(seq,
		keyboardInput{Type: inputKeyboard, Vk: vk},
		keyboardInput{Type: inputKeyboard, Vk: vk, Flags: keyeventfKeyup},
	)
	// (5) Release Ctrl only if we were the ones who pressed it.
	if !ctrlHeld {
		seq = append(seq, keyboardInput{Type: inputKeyboard, Vk: vkControl, Flags: keyeventfKeyup})
	}
	// (6) Re-press the modifiers we lifted, reverse order, so we hand the
	// keyboard back exactly as the user is still holding it.
	for i := len(neutralize) - 1; i >= 0; i-- {
		if held[i] {
			seq = append(seq, keyboardInput{Type: inputKeyboard, Vk: neutralize[i]})
		}
	}

	return sendInputs(seq)
}

// isKeyDown reports whether the given virtual key is currently pressed,
// according to Win32's GetAsyncKeyState. The high-order bit of the SHORT
// return is set when the key is down, so we test against 0x8000. Passing
// a "both sides" code like VK_CONTROL/VK_SHIFT/VK_MENU reports either the
// left or right physical key being held.
func isKeyDown(vk uint16) bool {
	r, _, _ := procGetAsyncKeyState.Call(uintptr(vk))
	return uint16(r)&0x8000 != 0
}

// sendInputs is the bare-bones wrapper around user32!SendInput. Splitting
// it out keeps sendCtrlV's two branches readable.
func sendInputs(inputs []keyboardInput) error {
	if len(inputs) == 0 {
		return nil
	}
	cbSize := unsafe.Sizeof(inputs[0])
	r, _, callErr := procSendInput.Call(
		uintptr(len(inputs)),
		uintptr(unsafe.Pointer(&inputs[0])),
		cbSize,
	)
	if r != uintptr(len(inputs)) {
		return fmt.Errorf("SendInput injected %d of %d events: %v", r, len(inputs), callErr)
	}
	return nil
}
