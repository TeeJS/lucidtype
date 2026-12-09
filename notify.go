// notify.go: show a tray balloon (a Windows notification) on LucidType's own
// tray icon — used to say WHY a dictation produced no text.
//
// Why this is a little roundabout: the tray icon belongs to the getlantern/
// systray library, which doesn't offer balloons and keeps its window handle
// private. But Windows identifies a tray icon by (owner window, icon ID), and
// the library always uses a window of class "SystrayClass" with icon ID 100.
// So we find OUR process's SystrayClass window and ask the shell to attach a
// balloon to that icon (Shell_NotifyIcon with NIM_MODIFY + NIF_INFO). Only the
// balloon fields change; the icon, tooltip and menu are untouched.
//
// On Windows 10/11 the balloon shows as a normal notification. If anything
// fails, we just log — a missing notice must never break dictation.
package main

import (
	"log"
	"os"
	"syscall"
	"unsafe"

	"github.com/lxn/win"
)

var procFindWindowExW = syscall.NewLazyDLL("user32.dll").NewProc("FindWindowExW")

// systrayIconID is the fixed icon ID getlantern/systray registers its icon
// with (systray_windows.go: `ID: 100`).
const systrayIconID = 100

// ourTrayWindow returns this process's systray window, or 0 if not found.
func ourTrayWindow() win.HWND {
	class, _ := syscall.UTF16PtrFromString("SystrayClass")
	me := uint32(os.Getpid())
	var prev uintptr
	for {
		h, _, _ := procFindWindowExW.Call(0, prev, uintptr(unsafe.Pointer(class)), 0)
		if h == 0 {
			return 0
		}
		var pid uint32
		win.GetWindowThreadProcessId(win.HWND(h), &pid)
		if pid == me {
			return win.HWND(h)
		}
		prev = h
	}
}

// showTrayNotice pops a balloon on LucidType's tray icon. isError picks the
// red error icon; otherwise it's the yellow warning icon.
func showTrayNotice(title, text string, isError bool) {
	log.Printf("notice: %s — %s", title, text)
	hwnd := ourTrayWindow()
	if hwnd == 0 {
		log.Print("notice: tray window not found; balloon skipped")
		return
	}
	var nid win.NOTIFYICONDATA
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = hwnd
	nid.UID = systrayIconID
	nid.UFlags = win.NIF_INFO
	copyUTF16(nid.SzInfoTitle[:], title)
	copyUTF16(nid.SzInfo[:], text)
	nid.DwInfoFlags = win.NIIF_WARNING
	if isError {
		nid.DwInfoFlags = win.NIIF_ERROR
	}
	if !win.Shell_NotifyIcon(win.NIM_MODIFY, &nid) {
		log.Print("notice: Shell_NotifyIcon failed; balloon skipped")
	}
}

// copyUTF16 writes s into a fixed UTF-16 buffer, truncating to fit and always
// leaving the terminating zero.
func copyUTF16(dst []uint16, s string) {
	u, _ := syscall.UTF16FromString(s)
	if len(u) > len(dst) {
		u = u[:len(dst)]
		u[len(u)-1] = 0
	}
	copy(dst, u)
}
