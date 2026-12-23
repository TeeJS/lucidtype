//go:build !windows

// clipboard_hold_other.go: Mac and Linux can only hold text for now. An image
// or a copied file is lost, and the clipboard is left empty after the paste.

package main

type clipSnapshot struct {
	text    string
	hasText bool
}

func snapshotClipboard() (clipSnapshot, bool) {
	text, ok := readClipboardText()
	return clipSnapshot{text: text, hasText: ok}, true
}

func restoreSnapshot(s clipSnapshot) error {
	if !s.hasText {
		return emptyClipboard()
	}
	return writeClipboardText(s.text)
}
