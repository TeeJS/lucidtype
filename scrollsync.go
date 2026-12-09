// scrollsync.go: keep the review window's Original and Proposed boxes
// scrolled together, so the line you're reading in one is the line you see
// in the other. (Bedrock's review screen scrolls both boxes as one.)
//
// How: a light poll (every 100 ms, on the GUI thread) reads each box's first
// visible line (EM_GETFIRSTVISIBLELINE — works for both the plain EDIT box
// and the RichEdit). Whichever box moved since the last poll leads; the
// other is scrolled by the difference (EM_LINESCROLL). Polling avoids
// subclassing two different window classes to catch every way a box can
// scroll (wheel, scrollbar drag, arrow keys, typing).
package main

import (
	"time"

	"github.com/lxn/walk"
	"github.com/lxn/win"
)

// scrollSyncStep is the pure decision: given both boxes' first visible line
// now (a = original, b = proposed) and at the last poll, return how many
// lines to scroll each box. Only one box moves per step: the follower.
func scrollSyncStep(a, b, lastA, lastB int) (scrollOrig, scrollProp int) {
	switch {
	case a != lastA && a != b: // the original moved: the proposed follows
		return 0, a - b
	case b != lastB && a != b: // the proposed moved: the original follows
		return b - a, 0
	}
	return 0, 0
}

// startScrollSync links two boxes until done is closed.
func startScrollSync(form walk.Form, orig, prop win.HWND, done <-chan struct{}) {
	if orig == 0 || prop == 0 {
		return
	}
	first := func(h win.HWND) int { return int(win.SendMessage(h, win.EM_GETFIRSTVISIBLELINE, 0, 0)) }
	lastA, lastB := 0, 0
	go func() {
		t := time.NewTicker(100 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				form.Synchronize(func() {
					a, b := first(orig), first(prop)
					so, sp := scrollSyncStep(a, b, lastA, lastB)
					if so != 0 {
						win.SendMessage(orig, win.EM_LINESCROLL, 0, uintptr(so))
					}
					if sp != 0 {
						win.SendMessage(prop, win.EM_LINESCROLL, 0, uintptr(sp))
					}
					// Re-read: a box can't scroll past its own end, so the
					// follower may stop short. Recording where it really is
					// keeps that from being mistaken for a user scroll.
					lastA, lastB = first(orig), first(prop)
				})
			}
		}
	}()
}
