// ui_hotkeyfield.go: the hotkey control used in setup and Settings
// (T.J., 2026-12-09: "show the defaults and have a button to make changes";
// "can they just type it?").
//
// It shows the hotkey as text, e.g. "Ctrl + `", next to a [Change] button.
// Change puts it in listening mode: the user presses the combination on the
// keyboard and it's recorded. Esc (or clicking elsewhere) cancels.
//
// How it hears the keys: Fyne delivers key presses to the focused widget, and
// only while OUR window is focused. That's ordinary window input, not a
// system-wide keyboard hook. One catch: LucidType's own global hotkeys would
// grab their chords before the window sees them (that's how RegisterHotKey
// works), so they are paused while listening (suspendHotkeys) and resumed
// afterwards.
package main

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

// hotkeyField is one hotkey's label + Change button.
type hotkeyField struct {
	mods []string
	key  string

	label   *widget.Label
	button  *widget.Button
	message *widget.Label // problems ("needs Ctrl, Alt, Shift or Win"), else hidden
	box     *fyne.Container
	catcher *keyCatcher
	win     func() fyne.Window

	// validate may refuse a recorded chord (e.g. already used by another
	// line); a non-empty return is shown and the old chord is kept.
	validate func(mods []string, key string) string
}

// newHotkeyField builds the control. win returns the window it lives in (for
// keyboard focus).
func newHotkeyField(mods []string, key string, win func() fyne.Window) *hotkeyField {
	f := &hotkeyField{mods: append([]string{}, mods...), key: key, win: win}
	f.label = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	f.message = widget.NewLabel("")
	f.message.Importance = widget.DangerImportance
	f.message.Hide()
	f.catcher = newKeyCatcher(f)
	f.button = widget.NewButton("Change", f.startListening)
	// A fixed-width slot for the text keeps the Change buttons lined up
	// from one line to the next.
	slot := container.New(layout.NewGridWrapLayout(fyne.NewSize(230, f.label.MinSize().Height)), f.label)
	f.box = container.NewVBox(container.NewHBox(slot, f.button, f.catcher), f.message)
	f.showChord()
	return f
}

// Modifiers / Key are the recorded chord, in config form ("Ctrl", "Backtick").
func (f *hotkeyField) Modifiers() []string { return f.mods }
func (f *hotkeyField) Key() string         { return f.key }

func (f *hotkeyField) showChord() { f.label.SetText(hotkeyLabel(f.mods, f.key)) }

func (f *hotkeyField) startListening() {
	f.message.Hide()
	f.label.SetText("Press the keys…  (Esc cancels)")
	f.button.Disable()
	suspendHotkeys()
	f.catcher.listening = true
	f.catcher.held = map[string]bool{}
	if w := f.win(); w != nil {
		w.Canvas().Focus(f.catcher)
	}
}

// stopListening ends listening mode; msg (if any) is shown under the line.
func (f *hotkeyField) stopListening(msg string) {
	if !f.catcher.listening {
		return
	}
	f.catcher.listening = false
	resumeHotkeys()
	f.button.Enable()
	f.showChord()
	if msg != "" {
		f.message.SetText(msg)
		f.message.Show()
	}
	if w := f.win(); w != nil {
		w.Canvas().Unfocus()
	}
}

// record is called with a complete combination.
func (f *hotkeyField) record(mods []string, key string) {
	if len(mods) == 0 {
		f.stopListening("A hotkey needs Ctrl, Alt, Shift or Win plus one more key.")
		return
	}
	if f.validate != nil {
		if msg := f.validate(mods, key); msg != "" {
			f.stopListening(msg)
			return
		}
	}
	f.mods, f.key = mods, key
	f.stopListening("")
}

// hotkeyLabel shows a chord for people: "Ctrl + Shift + `".
func hotkeyLabel(mods []string, key string) string {
	parts := make([]string, len(mods))
	for i, m := range mods {
		parts[i] = modifierLabel(m) // as stored on Windows; Option / Cmd on a Mac
	}
	if strings.EqualFold(key, "Backtick") {
		key = "`"
	}
	return strings.Join(append(parts, key), " + ")
}

// ---- keyCatcher: the invisible, focusable widget that hears the keys ----

type keyCatcher struct {
	widget.BaseWidget
	field     *hotkeyField
	listening bool
	held      map[string]bool // modifiers currently down, by config name
}

func newKeyCatcher(f *hotkeyField) *keyCatcher {
	c := &keyCatcher{field: f, held: map[string]bool{}}
	c.ExtendBaseWidget(c)
	return c
}

func (c *keyCatcher) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewWithoutLayout())
}

// Focusable: we only want focus while listening.
func (c *keyCatcher) FocusGained() {}
func (c *keyCatcher) FocusLost() {
	if c.listening {
		c.field.stopListening("")
	}
}
func (c *keyCatcher) TypedRune(rune)          {}
func (c *keyCatcher) TypedKey(*fyne.KeyEvent) {}

var _ desktop.Keyable = (*keyCatcher)(nil)

// modifierName maps Fyne's modifier keys to our config names.
func modifierName(k fyne.KeyName) string {
	switch k {
	case desktop.KeyControlLeft, desktop.KeyControlRight:
		return "Ctrl"
	case desktop.KeyAltLeft, desktop.KeyAltRight:
		return "Alt"
	case desktop.KeyShiftLeft, desktop.KeyShiftRight:
		return "Shift"
	case desktop.KeySuperLeft, desktop.KeySuperRight:
		return "Win"
	}
	return ""
}

// hotkeyKeyName maps a Fyne key to our config key name, or "" if LucidType
// can't use it as a hotkey key (see keyByName in hotkeymap.go).
func hotkeyKeyName(k fyne.KeyName) string {
	if k == fyne.KeyBackTick {
		return "Backtick"
	}
	if k == fyne.KeySpace {
		return "Space"
	}
	if _, ok := keyByName[strings.ToLower(string(k))]; ok {
		return string(k)
	}
	return ""
}

func (c *keyCatcher) KeyDown(e *fyne.KeyEvent) {
	if !c.listening {
		return
	}
	if e.Name == fyne.KeyEscape {
		c.field.stopListening("")
		return
	}
	if m := modifierName(e.Name); m != "" {
		c.held[m] = true
		return
	}
	key := hotkeyKeyName(e.Name)
	if key == "" {
		c.field.stopListening("That key can't be used. Use a letter, a number, F1–F12, Space or `.")
		return
	}
	var mods []string
	for _, m := range AllowedModifiers { // fixed order: Ctrl, Alt, Shift, Win
		if c.held[m] {
			mods = append(mods, m)
		}
	}
	c.field.record(mods, key)
}

func (c *keyCatcher) KeyUp(e *fyne.KeyEvent) {
	if m := modifierName(e.Name); m != "" {
		delete(c.held, m)
	}
}

// hotkeyClash returns a message if chord (mods+key) is already used by one of
// the other fields, else "".
func hotkeyClash(self *hotkeyField, names map[*hotkeyField]string, mods []string, key string) string {
	want := HotkeyDisplay(mods, key)
	for other, name := range names {
		if other != self && HotkeyDisplay(other.mods, other.key) == want {
			return hotkeyLabel(mods, key) + " is already the " + name + " hotkey. Pick another."
		}
	}
	return ""
}

// linkHotkeyFields makes each field refuse a chord another one already uses.
func linkHotkeyFields(names map[*hotkeyField]string) {
	for f := range names {
		f := f
		f.validate = func(mods []string, key string) string { return hotkeyClash(f, names, mods, key) }
	}
}
