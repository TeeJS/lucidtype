//go:build linux

// pill_linux.go: the recording bar's window on Linux.
//
// Wayland gives an ordinary app no say over where its window goes or
// whether it takes focus. X11 does, and every KDE session runs XWayland,
// so LucidType's windows are X11 windows (platform_linux.go picks that at
// startup). The bar is made an "override-redirect" window: the window
// manager leaves it alone, so it has no title bar, never takes keyboard
// focus, sits above other windows, and LucidType can put it anywhere.
//
// The X11 calls are made in-process (github.com/jezek/xgb, pure Go) on a
// second connection to the display; nothing is started.
package main

import (
	"log"
	"math"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver"
	"github.com/jezek/xgb"
	"github.com/jezek/xgb/randr"
	"github.com/jezek/xgb/xproto"
)

var (
	xOnce    sync.Once
	xConn    *xgb.Conn
	xRoot    xproto.Window
	xHasRand bool
)

// xDisplay connects to the X display once. nil if there is none (a pure
// Wayland session without XWayland): the bar is then an ordinary window.
func xDisplay() *xgb.Conn {
	xOnce.Do(func() {
		c, err := xgb.NewConn()
		if err != nil {
			log.Printf("recording bar: no X display (%v); the desktop will place the bar", err)
			return
		}
		xConn = c
		xRoot = xproto.Setup(c).DefaultScreen(c).Root
		xHasRand = randr.Init(c) == nil
	})
	return xConn
}

// pillXWindow returns the bar's X11 window id, or 0.
func pillXWindow(w fyne.Window) xproto.Window {
	nw, ok := w.(driver.NativeWindow)
	if !ok {
		return 0
	}
	var id xproto.Window
	nw.RunNative(func(ctx any) {
		if xc, ok := ctx.(driver.X11WindowContext); ok {
			id = xproto.Window(xc.WindowHandle)
		}
	})
	return id
}

type pillRect struct{ x, y, w, h int }

// pillWorkArea is the part of the main screen the bar may use: the primary
// monitor, minus the panel (KDE publishes that as _NET_WORKAREA).
func pillWorkArea(c *xgb.Conn) pillRect {
	scr := xproto.Setup(c).DefaultScreen(c)
	mon := pillRect{0, 0, int(scr.WidthInPixels), int(scr.HeightInPixels)}
	if xHasRand {
		if r, err := randr.GetMonitors(c, xRoot, true).Reply(); err == nil && len(r.Monitors) > 0 {
			m := r.Monitors[0]
			for _, cand := range r.Monitors {
				if cand.Primary {
					m = cand
					break
				}
			}
			mon = pillRect{int(m.X), int(m.Y), int(m.Width), int(m.Height)}
		}
	}
	work := mon
	if a, err := xproto.InternAtom(c, true, uint16(len("_NET_WORKAREA")), "_NET_WORKAREA").Reply(); err == nil && a.Atom != 0 {
		if p, err := xproto.GetProperty(c, false, xRoot, a.Atom, xproto.AtomCardinal, 0, 4).Reply(); err == nil && p.Format == 32 && len(p.Value) >= 16 {
			wa := pillRect{int(xgb.Get32(p.Value[0:])), int(xgb.Get32(p.Value[4:])), int(xgb.Get32(p.Value[8:])), int(xgb.Get32(p.Value[12:]))}
			// Keep only the part of the work area on the chosen monitor.
			x0, y0 := max(mon.x, wa.x), max(mon.y, wa.y)
			x1, y1 := min(mon.x+mon.w, wa.x+wa.w), min(mon.y+mon.h, wa.y+wa.h)
			if x1-x0 > 100 && y1-y0 > 100 {
				work = pillRect{x0, y0, x1 - x0, y1 - y0}
			}
		}
	}
	if work == mon {
		work.h -= 48 // no work area published: stay clear of a usual panel
	}
	return work
}

// makePillNonActivating hands the bar's window to LucidType alone: no
// title bar, no keyboard focus, above other windows. Changing that on a
// window that is already showing needs it hidden and shown again.
func makePillNonActivating(w fyne.Window) {
	c := xDisplay()
	id := pillXWindow(w)
	if c == nil || id == 0 {
		return
	}
	xproto.UnmapWindow(c, id)
	xproto.ChangeWindowAttributes(c, id, xproto.CwOverrideRedirect, []uint32{1})
	xproto.MapWindow(c, id)
	xproto.ConfigureWindow(c, id, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove})
	c.Sync()
}

func pillMoveTo(c *xgb.Conn, id xproto.Window, x, y int) {
	xproto.ConfigureWindow(c, id,
		xproto.ConfigWindowX|xproto.ConfigWindowY|xproto.ConfigWindowStackMode,
		[]uint32{uint32(int32(x)), uint32(int32(y)), xproto.StackModeAbove})
	c.Sync()
}

func clampInt(v, lo, hi int) int {
	if hi < lo {
		hi = lo
	}
	return max(lo, min(v, hi))
}

// placePill puts the bar where the user dragged it (pillSavedPos; see
// PillPos in config.go for the convention), or at the bottom centre of the
// main screen, just above the panel. Same rules as Windows. Fyne thread.
func placePill(w fyne.Window, size fyne.Size) {
	c := xDisplay()
	id := pillXWindow(w)
	if c == nil || id == 0 {
		return
	}
	scale := float64(w.Canvas().Scale())
	pw, ph := int(float64(size.Width)*scale+0.5), int(float64(size.Height)*scale+0.5)
	gap := int(12 * scale)
	work := pillWorkArea(c)
	x := work.x + (work.w-pw)/2
	y := work.y + work.h - ph - gap
	if p := pillSavedPos; p != nil {
		x = work.x + int(math.Round(p.X*float64(work.w-pw)))
		y = work.y + work.h - int(math.Round(p.Y*float64(work.h))) - ph
		x = clampInt(x, work.x, work.x+work.w-pw)
		y = clampInt(y, work.y, work.y+work.h-ph)
	}
	pillMoveTo(c, id, x, y)
}

// pillGeometry is the bar's position and size in screen pixels.
func pillGeometry(c *xgb.Conn, id xproto.Window) (pillRect, bool) {
	g, err := xproto.GetGeometry(c, xproto.Drawable(id)).Reply()
	if err != nil {
		return pillRect{}, false
	}
	t, err := xproto.TranslateCoordinates(c, id, xRoot, 0, 0).Reply()
	if err != nil {
		return pillRect{}, false
	}
	return pillRect{int(t.DstX), int(t.DstY), int(g.Width), int(g.Height)}, true
}

// The drag's starting point: the cursor and the bar's top-left, in screen
// pixels. Fyne thread only.
var pillDragFrom struct {
	ok            bool
	cursorX, curY int
	windowX, winY int
}

func pillPointer(c *xgb.Conn) (x, y int, button1, ok bool) {
	p, err := xproto.QueryPointer(c, xRoot).Reply()
	if err != nil {
		return 0, 0, false, false
	}
	return int(p.RootX), int(p.RootY), p.Mask&xproto.ButtonMask1 != 0, true
}

// pillDragStart notes where the cursor and the bar are as a drag begins.
func pillDragStart(w fyne.Window) {
	pillDragFrom.ok = false
	c := xDisplay()
	id := pillXWindow(w)
	if c == nil || id == 0 {
		return
	}
	g, ok := pillGeometry(c, id)
	px, py, _, ok2 := pillPointer(c)
	if !ok || !ok2 {
		return
	}
	pillDragFrom.ok = true
	pillDragFrom.cursorX, pillDragFrom.curY = px, py
	pillDragFrom.windowX, pillDragFrom.winY = g.x, g.y
}

// pillPrimaryButtonDown reports whether the left mouse button is held.
func pillPrimaryButtonDown() bool {
	c := xDisplay()
	if c == nil {
		return false
	}
	_, _, down, ok := pillPointer(c)
	return ok && down
}

// pillDragMove moves the bar by as far as the cursor has moved since the
// drag began, keeping it on the screen.
func pillDragMove(w fyne.Window) {
	c := xDisplay()
	id := pillXWindow(w)
	if c == nil || id == 0 || !pillDragFrom.ok {
		return
	}
	px, py, _, ok := pillPointer(c)
	g, ok2 := pillGeometry(c, id)
	if !ok || !ok2 {
		return
	}
	work := pillWorkArea(c)
	x := clampInt(pillDragFrom.windowX+px-pillDragFrom.cursorX, work.x, work.x+work.w-g.w)
	y := clampInt(pillDragFrom.winY+py-pillDragFrom.curY, work.y, work.y+work.h-g.h)
	pillMoveTo(c, id, x, y)
}

// pillPositionFraction reports where the bar is, in PillPos's terms.
func pillPositionFraction(w fyne.Window) (fx, fy float64, ok bool) {
	c := xDisplay()
	id := pillXWindow(w)
	if c == nil || id == 0 {
		return 0, 0, false
	}
	g, ok := pillGeometry(c, id)
	if !ok {
		return 0, 0, false
	}
	work := pillWorkArea(c)
	if free := work.w - g.w; free > 0 {
		fx = float64(g.x-work.x) / float64(free)
	}
	if work.h > 0 {
		fy = float64(work.y+work.h-(g.y+g.h)) / float64(work.h)
	}
	return math.Max(0, math.Min(1, fx)), math.Max(0, math.Min(1, fy)), true
}
