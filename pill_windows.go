//go:build windows

// pill_windows.go: the Windows half of the helper pill (pill.go): keep it
// from ever taking focus, and place it on the right screen.
package main

import (
	"log"
	"math"
	"unsafe"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver"
	"golang.design/x/hotkey"
	"golang.org/x/sys/windows"
)

// pillEscKey is Esc's virtual-key code, claimed (with no modifier keys) only
// while the pill records.
const pillEscKey = hotkey.KeyEscape

var (
	procGetWindowLongPtrW = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW = user32.NewProc("SetWindowLongPtrW")
	procMonitorFromWindow = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW   = user32.NewProc("GetMonitorInfoW")
	procGetWindowRect     = user32.NewProc("GetWindowRect")
	procGetCursorPos      = user32.NewProc("GetCursorPos")
	procGetSystemMetrics  = user32.NewProc("GetSystemMetrics")

	// DwmSetWindowAttribute rounds the pill's window itself (Windows 11).
	procDwmSetWindowAttribute = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
)

const (
	gwlExStyle           = ^uintptr(19) // GWL_EXSTYLE = -20
	wsExNoActivate       = 0x08000000   // clicks don't activate the window
	wsExToolWindow       = 0x00000080   // no taskbar button, not in Alt+Tab
	wsExTopmost          = 0x00000008
	swpNoSizeFlag        = 0x0001
	swpNoMoveFlag        = 0x0002
	swpNoZOrderFlag      = 0x0004
	swpNoActivateFlag    = 0x0010
	swpFrameChangedFlag  = 0x0020
	monitorDefaultToNear = 2
	pillTopmost          = ^uintptr(0) // HWND_TOPMOST = (HWND)-1

	dwmwaWindowCornerPreference = 33 // DWMWA_WINDOW_CORNER_PREFERENCE
	dwmwcpRound                 = 2  // DWMWCP_ROUND: Windows 11's standard 8 px corners
	dwmwaBorderColor            = 34 // DWMWA_BORDER_COLOR: the window's 1 px outline
)

// monitorInfo is Win32's MONITORINFO.
type monitorInfo struct {
	cbSize  uint32
	monitor windows.Rect
	work    windows.Rect // the screen minus the taskbar
	flags   uint32
}

// pillWork is the work area of the screen the pill opened on: the screen of
// the window the user was typing in. Remembered so a growing pill (the Style
// menu) stays put. Touched only on the Fyne thread.
var pillWork windows.Rect

// makePillNonActivating marks the pill's window "no activate" (clicking it
// doesn't move keyboard focus), a tool window (no taskbar button) and
// always-on-top. It also notes which screen to use: the one with the window
// the user is typing in, which is still the foreground window.
// Must run on the Fyne thread, after Show.
func makePillNonActivating(w fyne.Window) {
	nw, ok := w.(driver.NativeWindow)
	if !ok {
		log.Print("recording bar: window has no native handle")
		return
	}
	nw.RunNative(func(ctx any) {
		wc, ok := ctx.(driver.WindowsWindowContext)
		if !ok {
			return
		}
		h := wc.HWND
		// Round the window itself, so no square corners show behind the
		// pill. The Mac half does the same with an 8 pt corner. Windows 10
		// doesn't know this attribute and keeps square corners; the pill's
		// background is square too, so nothing odd shows there either.
		pref := uint32(dwmwcpRound)
		procDwmSetWindowAttribute.Call(h, dwmwaWindowCornerPreference,
			uintptr(unsafe.Pointer(&pref)), unsafe.Sizeof(pref))
		// A bright outline in the theme's accent blue (the selected button's
		// colour), so the dark pill stands out over dark windows (T.J.,
		// #648). DWM draws it along the rounded edge. COLORREF is 0x00BBGGRR.
		r, g, b, _ := pillBorderColor().RGBA()
		border := uint32(r>>8) | uint32(g>>8)<<8 | uint32(b>>8)<<16
		procDwmSetWindowAttribute.Call(h, dwmwaBorderColor,
			uintptr(unsafe.Pointer(&border)), unsafe.Sizeof(border))
		ex, _, _ := procGetWindowLongPtrW.Call(h, gwlExStyle)
		procSetWindowLongPtrW.Call(h, gwlExStyle, ex|wsExNoActivate|wsExToolWindow|wsExTopmost)
		procSetWindowPos.Call(h, pillTopmost, 0, 0, 0, 0,
			swpNoMoveFlag|swpNoSizeFlag|swpNoActivateFlag|swpFrameChangedFlag)

		fg, _, _ := procGetForegroundWindow.Call()
		if fg == 0 {
			fg = h
		}
		mon, _, _ := procMonitorFromWindow.Call(fg, monitorDefaultToNear)
		mi := monitorInfo{cbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
		if r, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi))); r != 0 {
			pillWork = mi.work
		}
	})
}

// placePill puts the pill where the user dragged it (pillSavedPos), or at
// the bottom centre of the remembered work area, just above the taskbar. size is in Fyne units; the window's own scale
// turns it into pixels. Must run on the Fyne thread.
func placePill(w fyne.Window, size fyne.Size) {
	nw, ok := w.(driver.NativeWindow)
	if !ok {
		return
	}
	scale := w.Canvas().Scale()
	pw, ph := int32(size.Width*scale+0.5), int32(size.Height*scale+0.5)
	gap := int32(12 * scale)
	nw.RunNative(func(ctx any) {
		wc, ok := ctx.(driver.WindowsWindowContext)
		if !ok {
			return
		}
		work := pillWork
		if work.Right <= work.Left {
			return // no screen recorded; leave it where GLFW put it
		}
		x := work.Left + (work.Right-work.Left-pw)/2
		y := work.Bottom - ph - gap
		if p := pillSavedPos; p != nil { // see PillPos for the convention
			x = work.Left + int32(math.Round(p.X*float64(work.Right-work.Left-pw)))
			y = work.Bottom - int32(math.Round(p.Y*float64(work.Bottom-work.Top))) - ph
			x = clampInt32(x, work.Left, work.Right-pw)
			y = clampInt32(y, work.Top, work.Bottom-ph)
		}
		procSetWindowPos.Call(wc.HWND, pillTopmost, uintptr(x), uintptr(y), uintptr(pw), uintptr(ph),
			swpNoActivateFlag)
	})
}

// winPoint is Win32's POINT.
type winPoint struct{ X, Y int32 }

// The drag's starting point: the cursor and the window's top-left, in
// screen pixels. Fyne thread only.
var pillDragFrom struct{ cursor, window winPoint }

// pillDragStart notes where the cursor and the pill are as a drag begins.
func pillDragStart(w fyne.Window) {
	nw, ok := w.(driver.NativeWindow)
	if !ok {
		return
	}
	nw.RunNative(func(ctx any) {
		wc, ok := ctx.(driver.WindowsWindowContext)
		if !ok {
			return
		}
		var r windows.Rect
		procGetWindowRect.Call(wc.HWND, uintptr(unsafe.Pointer(&r)))
		procGetCursorPos.Call(uintptr(unsafe.Pointer(&pillDragFrom.cursor)))
		pillDragFrom.window = winPoint{X: r.Left, Y: r.Top}
	})
}

// pillDragMove puts the pill where the drag has taken it: its start spot
// plus how far the cursor has moved, kept inside the work area.
// SWP_NOACTIVATE: moving it never takes focus from the app being typed in.
func pillDragMove(w fyne.Window) {
	nw, ok := w.(driver.NativeWindow)
	if !ok {
		return
	}
	nw.RunNative(func(ctx any) {
		wc, ok := ctx.(driver.WindowsWindowContext)
		if !ok {
			return
		}
		var r windows.Rect
		var c winPoint
		procGetWindowRect.Call(wc.HWND, uintptr(unsafe.Pointer(&r)))
		procGetCursorPos.Call(uintptr(unsafe.Pointer(&c)))
		x := pillDragFrom.window.X + c.X - pillDragFrom.cursor.X
		y := pillDragFrom.window.Y + c.Y - pillDragFrom.cursor.Y
		if work := pillWork; work.Right > work.Left {
			x = clampInt32(x, work.Left, work.Right-(r.Right-r.Left))
			y = clampInt32(y, work.Top, work.Bottom-(r.Bottom-r.Top))
		}
		procSetWindowPos.Call(wc.HWND, pillTopmost, uintptr(x), uintptr(y), 0, 0,
			swpNoSizeFlag|swpNoActivateFlag)
	})
}

// pillPositionFraction reports where the pill is now, in PillPos's
// fractions. ok is false when it can't tell.
func pillPositionFraction(w fyne.Window) (fx, fy float64, ok bool) {
	nw, isNative := w.(driver.NativeWindow)
	if !isNative {
		return 0, 0, false
	}
	nw.RunNative(func(ctx any) {
		wc, isWin := ctx.(driver.WindowsWindowContext)
		if !isWin {
			return
		}
		var r windows.Rect
		if got, _, _ := procGetWindowRect.Call(wc.HWND, uintptr(unsafe.Pointer(&r))); got == 0 {
			return
		}
		work := pillWork
		freeW := (work.Right - work.Left) - (r.Right - r.Left)
		workH := work.Bottom - work.Top
		if work.Right <= work.Left || freeW <= 0 || workH <= 0 {
			return
		}
		fx = clampUnit(float64(r.Left-work.Left) / float64(freeW))
		fy = clampUnit(float64(work.Bottom-r.Bottom) / float64(workH))
		ok = true
	})
	return fx, fy, ok
}

func clampInt32(v, lo, hi int32) int32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// pillPrimaryButtonDown reports whether the primary mouse button is held.
// GetAsyncKeyState reads the PHYSICAL button, so with the buttons swapped
// (left-handed mouse setting) the primary one is VK_RBUTTON.
func pillPrimaryButtonDown() bool {
	const vkLButton, vkRButton, smSwapButton = 0x01, 0x02, 23
	vk := uintptr(vkLButton)
	if swapped, _, _ := procGetSystemMetrics.Call(smSwapButton); swapped != 0 {
		vk = vkRButton
	}
	st, _, _ := procGetAsyncKeyState.Call(vk)
	return st&0x8000 != 0
}
