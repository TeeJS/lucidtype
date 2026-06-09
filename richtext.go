// richtext.go: a minimal walk wrapper around the Win32 RichEdit control,
// used by the review window to render the ORIGINAL text with the words the
// proposal changes shown in dark red.
//
// Why this exists: walk's TextEdit is a plain Win32 EDIT control, and EDIT
// supports exactly ONE text color for the whole box. Per-word color needs
// RichEdit. walk doesn't wrap RichEdit, but it exports the same plumbing its
// own controls are built from — InitWidget creates a child window of any
// registered class and hooks it into walk's layout, font, and event
// machinery (so KeyDown etc. still work). The one extra requirement is that
// msftedit.dll must already be loaded when CreateWindowEx asks for the
// "RICHEDIT50W" class, or creation fails with "class not registered".
package main

import (
	"syscall"
	"unsafe"

	"github.com/lxn/walk"
	"github.com/lxn/win"
	"golang.org/x/sys/windows"
)

// msftedit is the DLL that registers the RICHEDIT50W window class.
var msftedit = windows.NewLazySystemDLL("msftedit.dll")

// colorChangedRed is a Win32 COLORREF, which is laid out 0x00BBGGRR (blue in
// the high byte, red in the low — the reverse of HTML's #RRGGBB). This is
// RGB(220, 0, 0) — brighter than CSS "darkred" (139,0,0), which field-testing
// showed was too close to plain black text to spot at a glance.
const colorChangedRed = 0x000000DC

// richTextBox is a read-only RichEdit hosted as a walk widget.
type richTextBox struct {
	walk.WidgetBase
}

// newRichTextBox creates the control as a child of parent (walk adds it to
// the parent's layout automatically, in creation order).
func newRichTextBox(parent walk.Container) (*richTextBox, error) {
	if err := msftedit.Load(); err != nil {
		return nil, err
	}
	rtb := new(richTextBox)
	if err := walk.InitWidget(
		rtb,
		parent,
		win.MSFTEDIT_CLASS, // "RICHEDIT50W"
		win.WS_TABSTOP|win.WS_VISIBLE|win.WS_VSCROLL|win.ES_MULTILINE|win.ES_AUTOVSCROLL|win.ES_READONLY,
		win.WS_EX_CLIENTEDGE, // the sunken border TextEdit has
	); err != nil {
		return nil, err
	}
	return rtb, nil
}

// CreateLayoutItem tells walk's layout engine how the box wants to be sized.
// Greedy = grab available space in both directions, same as a TextEdit.
func (*richTextBox) CreateLayoutItem(_ *walk.LayoutContext) walk.LayoutItem {
	return walk.NewGreedyLayoutItem()
}

// SetSegments replaces the box's content, rendering changed segments in dark
// red and the rest in the default text color.
//
// RichEdit character indexing has a famous trap — it counts a \r\n pair as
// ONE position, so ranges computed from Go string offsets drift one short per
// line. We sidestep indexes entirely by BUILDING the text segment by segment:
// park the caret at the end (EM_SETSEL), set the color at the insertion point
// (EM_SETCHARFORMAT with SCF_SELECTION — on an empty selection it formats
// what gets typed/inserted next), then insert the segment (EM_REPLACESEL),
// which inherits that color. No index math, no trap.
func (rtb *richTextBox) SetSegments(segs []diffSegment) {
	empty, _ := syscall.UTF16PtrFromString("")
	rtb.SendMessage(win.WM_SETTEXT, 0, uintptr(unsafe.Pointer(empty)))

	for _, seg := range segs {
		txt, err := syscall.UTF16PtrFromString(toCRLF(seg.text))
		if err != nil {
			continue // text contained a NUL; skip the segment rather than crash
		}
		// Caret to the very end (a huge start collapses the selection there).
		rtb.SendMessage(win.EM_SETSEL, 0x7fffffff, 0x7fffffff)

		// The insertion-point format CARRIES OVER from the previous insert,
		// so both branches must set every attribute the other one touches —
		// the mask says "we are deciding color and boldness", and the effects
		// then turn each on or off explicitly.
		var cf win.CHARFORMAT
		cf.CbSize = uint32(unsafe.Sizeof(cf))
		cf.DwMask = win.CFM_COLOR | win.CFM_BOLD
		if seg.changed {
			cf.CrTextColor = colorChangedRed
			cf.DwEffects = win.CFE_BOLD // red + bold: color alone was too subtle
		} else {
			cf.DwEffects = win.CFE_AUTOCOLOR // default window text color, not bold
		}
		rtb.SendMessage(win.EM_SETCHARFORMAT, win.SCF_SELECTION, uintptr(unsafe.Pointer(&cf)))

		rtb.SendMessage(win.EM_REPLACESEL, 0 /* not undoable */, uintptr(unsafe.Pointer(txt)))
	}

	// Appending leaves the view scrolled to the bottom; snap back to the top.
	rtb.SendMessage(win.EM_SETSEL, 0, 0)
	rtb.SendMessage(win.EM_SCROLLCARET, 0, 0)
}
