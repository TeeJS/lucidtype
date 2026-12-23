// clipboard_hold.go: "Restore previous clipboard after pasting". LucidType
// has to use the clipboard to paste (and to copy a selection for Cleanup and
// Rewrite), so when the setting is on every flow holds what was there first
// and puts it back afterward.
//
// What can be held depends on the OS: snapshotClipboard and restoreSnapshot
// are in clipboard_hold_windows.go (everything: text, images, copied files,
// formatted text) and clipboard_hold_other.go (Mac and Linux: text only).

package main

import (
	"log"
	"time"
)

// restoreDelay is how long the target app gets to read the clipboard before we
// put the old contents back. Ctrl+V only asks the app to paste; a slow app
// reads the clipboard later, and would paste the OLD contents if we were
// quicker than it.
const restoreDelay = 400 * time.Millisecond

// heldClipboard is the user's clipboard as it was. The zero value holds
// nothing and every method on it does nothing.
type heldClipboard struct {
	snap clipSnapshot
	ok   bool
}

// holdClipboard remembers the clipboard, if the user asked for it back. Call
// it BEFORE anything writes to the clipboard.
func holdClipboard() heldClipboard {
	// Clipboard-only mode pastes nothing: the text has to stay there.
	if !currentConfig().RestoreClipboard || clipboardOnly() {
		return heldClipboard{}
	}
	snap, ok := snapshotClipboard()
	if !ok {
		// Couldn't read it. Leave whatever we put there rather than emptying.
		log.Print("clipboard: couldn't read it, so it won't be restored")
	}
	return heldClipboard{snap: snap, ok: ok}
}

// restore puts the held contents back now. Use it when nothing was pasted.
// A failure is only logged: the text the user asked for has already arrived.
func (h heldClipboard) restore() {
	if !h.ok {
		return
	}
	if err := restoreSnapshot(h.snap); err != nil {
		log.Printf("clipboard: restore failed: %v", err)
	}
}

// restoreAfterPaste is restore for right after a paste keystroke.
func (h heldClipboard) restoreAfterPaste() {
	if !h.ok {
		return
	}
	time.Sleep(restoreDelay)
	h.restore()
}
