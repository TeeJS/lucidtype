//go:build windows

// notify_windows.go: show a tray balloon (a Windows notification) on
// LucidType's own tray icon — used to say WHY a dictation produced no text
// (mic missing, silent, too quiet).
//
// Why not Fyne's app.SendNotification: on Windows, Fyne shows notifications
// by launching PowerShell with "-ExecutionPolicy Bypass" and a generated
// script. Spawning a shell like that is exactly what endpoint protection
// (EDR) flags, and CLAUDE.md's EDR rules forbid it. So we keep the native
// route the app has always used.
//
// How: Windows identifies a tray icon by (owner window, icon ID). Fyne's tray
// comes from the fyne.io/systray library, which — like the getlantern library
// it replaced — always uses a window of class "SystrayClass" and icon ID 100.
// We find OUR process's SystrayClass window and ask the shell to attach a
// balloon to that icon (Shell_NotifyIcon with NIM_MODIFY + NIF_INFO). Only the
// balloon fields change; the icon, tooltip and menu are untouched.
//
// On Windows 10/11 the balloon shows as a normal notification. If anything
// fails we just log — a missing notice must never break dictation.
package main

import (
	"log"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procFindWindowExW    = user32.NewProc("FindWindowExW")
	procShellNotifyIconW = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
)

// systrayIconID is the fixed icon ID fyne.io/systray registers its icon with
// (systray_windows.go: `ID: 100`). systrayClass is its window class.
const (
	systrayIconID = 100
	systrayClass  = "SystrayClass"
)

// Shell_NotifyIcon constants (shellapi.h).
const (
	nimModify   = 0x00000001
	nifInfo     = 0x00000010
	niifWarning = 0x00000002
	niifError   = 0x00000003
)

// notifyIconData mirrors Win32's NOTIFYICONDATAW. Go lays out the fields with
// the same alignment rules as C on 64-bit Windows, so this matches the C
// struct byte for byte (cbSize tells Windows which version we're using).
type notifyIconData struct {
	CbSize           uint32
	HWnd             windows.HWND
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            windows.Handle
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32 // union with uTimeout
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         windows.GUID
	HBalloonIcon     windows.Handle
}

// ourTrayWindow returns this process's systray window, or 0 if not found.
// There can be several SystrayClass windows on the desktop (other apps use the
// same library), so we walk them and keep the one our process owns.
func ourTrayWindow() windows.HWND {
	class, _ := windows.UTF16PtrFromString(systrayClass)
	me := uint32(os.Getpid())
	var prev uintptr
	for {
		h, _, _ := procFindWindowExW.Call(0, prev, uintptr(unsafe.Pointer(class)), 0)
		if h == 0 {
			return 0
		}
		var pid uint32
		windows.GetWindowThreadProcessId(windows.HWND(h), &pid)
		if pid == me {
			return windows.HWND(h)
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
	var nid notifyIconData
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = hwnd
	nid.UID = systrayIconID
	nid.UFlags = nifInfo
	copyUTF16(nid.SzInfoTitle[:], title)
	copyUTF16(nid.SzInfo[:], text)
	nid.DwInfoFlags = niifWarning
	if isError {
		nid.DwInfoFlags = niifError
	}
	if r, _, _ := procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid))); r == 0 {
		log.Print("notice: Shell_NotifyIcon failed; balloon skipped")
	}
}

// copyUTF16 writes s into a fixed UTF-16 buffer, truncating to fit and always
// leaving the terminating zero.
func copyUTF16(dst []uint16, s string) {
	u, _ := windows.UTF16FromString(s)
	if len(u) > len(dst) {
		u = u[:len(dst)]
		u[len(u)-1] = 0
	}
	copy(dst, u)
}
