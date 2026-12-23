//go:build windows

// clipboard_hold_windows.go: copy everything on the clipboard, and put it
// back.
//
// The Windows clipboard holds one item in several "formats" at once: a copied
// picture is there as a bitmap and maybe a PNG, copied cells as text, HTML and
// more. Restoring means saving each format's bytes and setting them all again.
//
// Most formats are a block of global memory, which can be copied byte for
// byte. A few are handles to drawing objects instead; those are skipped.
// Windows rebuilds the ones that matter from the others (a CF_BITMAP from the
// saved CF_DIB, for instance).

package main

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procEnumClipboardFormats    = user32.NewProc("EnumClipboardFormats")
	procGetClipboardFormatNameW = user32.NewProc("GetClipboardFormatNameW")
	procGlobalSize              = kernel32.NewProc("GlobalSize")
)

type clipFormat struct {
	id   uintptr
	data []byte
}

type clipSnapshot []clipFormat

// copyableFormat reports whether a format's handle is plain global memory
// that means the same thing when set again.
func copyableFormat(id uintptr, name string) bool {
	switch id {
	case 2, 3, 9, 14, // bitmap, metafile, palette, enhanced metafile
		0x80, 0x82, 0x83, 0x8E: // owner-drawn and "display" versions of those
		return false
	}
	if id >= 0x200 && id <= 0x3FF { // app-private and GDI object ranges
		return false
	}
	// OLE's own bookkeeping points at the copying app's live window. Set again
	// by us it would send readers to data that isn't there any more.
	return name != "DataObject" && name != "Ole Private Data"
}

func clipFormatName(id uintptr) string {
	var buf [128]uint16
	n, _, _ := procGetClipboardFormatNameW.Call(id, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf[:n]) // n is 0 for the built-in formats
}

// snapshotClipboard returns every copyable format. An empty clipboard is a
// valid (empty) snapshot; false means the clipboard couldn't be opened.
func snapshotClipboard() (clipSnapshot, bool) {
	if err := openClipboard(); err != nil {
		return nil, false
	}
	defer closeClipboard()

	var snap clipSnapshot
	for id := uintptr(0); ; {
		id, _, _ = procEnumClipboardFormats.Call(id)
		if id == 0 {
			return snap, true
		}
		if !copyableFormat(id, clipFormatName(id)) {
			continue
		}
		if data := globalBytes(id); data != nil {
			snap = append(snap, clipFormat{id: id, data: data})
		}
	}
}

// globalBytes copies one format out of the open clipboard, or returns nil.
func globalBytes(id uintptr) []byte {
	handle, _, _ := procGetClipboardData.Call(id)
	if handle == 0 {
		return nil
	}
	size, _, _ := procGlobalSize.Call(handle)
	if size == 0 {
		return nil
	}
	ptr, _, _ := procGlobalLock.Call(handle)
	if ptr == 0 {
		return nil
	}
	defer procGlobalUnlock.Call(handle)
	out := make([]byte, size)
	copy(out, unsafe.Slice((*byte)(unsafe.Pointer(ptr)), size))
	return out
}

// restoreSnapshot replaces the clipboard with the saved formats.
func restoreSnapshot(snap clipSnapshot) error {
	if err := openClipboard(); err != nil {
		return err
	}
	defer closeClipboard()
	if r, _, _ := procEmptyClipboard.Call(); r == 0 {
		return errors.New("EmptyClipboard failed")
	}
	var firstErr error
	for _, f := range snap {
		if err := setClipboardBytes(f.id, f.data); err != nil && firstErr == nil {
			firstErr = err // keep going: the other formats are still worth having
		}
	}
	return firstErr
}

// setClipboardBytes puts one format on the open clipboard.
func setClipboardBytes(id uintptr, data []byte) error {
	hMem, _, _ := procGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
	if hMem == 0 {
		return errors.New("GlobalAlloc failed")
	}
	dst, _, _ := procGlobalLock.Call(hMem)
	if dst == 0 {
		procGlobalFree.Call(hMem)
		return errors.New("GlobalLock failed")
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(dst)), len(data)), data)
	procGlobalUnlock.Call(hMem)
	// On success the clipboard owns hMem; on failure it is still ours to free.
	if r, _, _ := procSetClipboardData.Call(id, hMem); r == 0 {
		procGlobalFree.Call(hMem)
		return errors.New("SetClipboardData failed")
	}
	return nil
}
