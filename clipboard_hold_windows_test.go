//go:build windows

package main

import (
	"bytes"
	"runtime"
	"testing"
	"unsafe"
)

// privateClipboard moves this test process to its own window station, which
// has its own clipboard, so the test can't touch what the user has copied.
func privateClipboard(t *testing.T) {
	create := user32.NewProc("CreateWindowStationW")
	set := user32.NewProc("SetProcessWindowStation")
	get := user32.NewProc("GetProcessWindowStation")
	old, _, _ := get.Call()
	station, _, err := create.Call(0, 0, 0x37F /* WINSTA_ALL_ACCESS */, 0)
	if station == 0 {
		t.Skipf("can't make a private window station: %v", err)
	}
	if r, _, err := set.Call(station); r == 0 {
		t.Skipf("can't switch window station: %v", err)
	}
	t.Cleanup(func() { set.Call(old) })
}

func TestSnapshotRestoresImageAndOtherFormats(t *testing.T) {
	runtime.LockOSThread() // the clipboard is opened and closed per thread
	defer runtime.UnlockOSThread()
	privateClipboard(t)

	// A 2x2 32-bit CF_DIB: a BITMAPINFOHEADER and four pixels.
	const cfDIB = 8
	dib := make([]byte, 40+16)
	dib[0], dib[4], dib[8], dib[12], dib[14] = 40, 2, 2, 1, 32
	for i := 40; i < len(dib); i++ {
		dib[i] = byte(i)
	}
	name := []uint16{'P', 'N', 'G', 0}
	png, _, _ := user32.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(&name[0])))
	custom := []byte("not really a png")

	if err := restoreSnapshot(clipSnapshot{{cfDIB, dib}, {png, custom}}); err != nil {
		t.Fatal(err)
	}
	held, ok := snapshotClipboard()
	if !ok {
		t.Fatal("snapshot failed")
	}
	if err := writeClipboardText("dictated words"); err != nil {
		t.Fatal(err)
	}
	if err := restoreSnapshot(held); err != nil {
		t.Fatal(err)
	}

	after, ok := snapshotClipboard()
	if !ok {
		t.Fatal("second snapshot failed")
	}
	got := map[uintptr][]byte{}
	for _, f := range after {
		got[f.id] = f.data
	}
	// GlobalSize may round a block up, so compare the start.
	if !bytes.HasPrefix(got[cfDIB], dib) {
		t.Errorf("image not restored: %d bytes", len(got[cfDIB]))
	}
	if !bytes.HasPrefix(got[png], custom) {
		t.Errorf("custom format not restored: %q", got[png])
	}
	if _, ok := got[cfUnicodeText]; ok {
		t.Error("the pasted text is still on the clipboard")
	}
}

func TestCopyableFormat(t *testing.T) {
	for _, id := range []uintptr{1, 8, 13, 15, 17, 0xC000} {
		if !copyableFormat(id, "") {
			t.Errorf("format %d should be copied", id)
		}
	}
	for _, id := range []uintptr{2, 3, 9, 14, 0x80, 0x250, 0x300} {
		if copyableFormat(id, "") {
			t.Errorf("format %d should be skipped", id)
		}
	}
	if copyableFormat(0xC001, "DataObject") {
		t.Error("OLE bookkeeping should be skipped")
	}
}
