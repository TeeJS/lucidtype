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
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

// hotkeyField is one hotkey's label + Change and Choose… buttons, with a
// line under them for problems: a refused recording ("needs Ctrl, Alt, Shift
// or Win"), or the saved hotkey not working (hotkeystatus.go).
type hotkeyField struct {
	action string // hotkeyActionDictation etc.: whose registration status to show
	mods   []string
	key    string

	label   *widget.Label
	button  *widget.Button
	choose  *widget.Button
	message *widget.Label // this field's own messages, else hidden
	status  *widget.Label // "… is already in use by another program", else hidden
	desktop *widget.Button // Linux: opens the desktop's own shortcut settings
	box     *fyne.Container
	catcher *keyCatcher
	win     func() fyne.Window

	removeListener func()

	// onLayout runs after the field shows or hides a line, so the window can
	// re-measure its scroll area (Fyne doesn't resize scroll content itself).
	onLayout func()

	// validate may refuse a recorded chord (e.g. already used by another
	// line); a non-empty return is shown and the old chord is kept.
	validate func(mods []string, key string) string
}

// newHotkeyField builds the control. win returns the window it lives in (for
// keyboard focus and the Choose… dialog). Call detach when the window closes.
func newHotkeyField(action string, mods []string, key string, win func() fyne.Window) *hotkeyField {
	f := &hotkeyField{action: action, mods: append([]string{}, mods...), key: key, win: win}
	f.label = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	f.message = widget.NewLabel("")
	f.message.Importance = widget.DangerImportance
	f.message.Hide()
	f.status = widget.NewLabel("")
	f.status.Importance = widget.DangerImportance
	f.status.Hide()
	f.catcher = newKeyCatcher(f)
	f.button = widget.NewButton("Change", f.startListening)
	// Choose… is the way in when pressing the keys doesn't work: some
	// combinations never reach LucidType's window.
	f.choose = widget.NewButton("Choose…", f.openChooser)
	// A fixed-width slot for the text keeps the Change buttons lined up
	// from one line to the next.
	slot := container.New(layout.NewGridWrapLayout(fyne.NewSize(230, f.label.MinSize().Height)), f.label)
	f.box = container.NewVBox(container.NewHBox(slot, f.button, f.choose, f.catcher), f.message, f.status)
	if hotkeysOwnedByDesktop {
		// The desktop keeps the keys (hotkey_linux.go): show the key it has
		// set, and send the user to its settings to change it.
		f.desktop = widget.NewButton("Change in "+desktopName+"'s shortcut settings…", openDesktopHotkeySettings)
		f.button.Hide()
		f.choose.Hide()
		f.box = container.NewVBox(container.NewHBox(slot, f.desktop), f.message, f.status)
	}
	f.showChord()
	f.refreshStatus()
	f.removeListener = onHotkeyStatus(func() { postToUI(f.refreshStatus) })
	return f
}

// postToUI runs fn on Fyne's thread (fyne.Do). A variable because Fyne's
// test driver runs fyne.Do on whichever goroutine calls it; the tests swap in
// a queue that they run on the test goroutine, as the real UI thread would.
var postToUI = fyne.Do

// detach stops the field following registration changes (its window closed).
func (f *hotkeyField) detach() {
	if f.removeListener != nil {
		f.removeListener()
		f.removeListener = nil
	}
}

// Modifiers / Key are the recorded chord, in config form ("Ctrl", "Backtick").
func (f *hotkeyField) Modifiers() []string { return f.mods }
func (f *hotkeyField) Key() string         { return f.key }

func (f *hotkeyField) showChord() {
	if hotkeysOwnedByDesktop {
		key := desktopHotkeyKey(f.action)
		if key == "" {
			key = "(no key set)"
		}
		f.label.SetText(key)
		return
	}
	f.label.SetText(hotkeyLabel(f.mods, f.key))
}

// statusText is the line under the field for its registration result, or ""
// when there's nothing wrong (or the field shows a chord that isn't saved
// yet, which hasn't been tried).
func (f *hotkeyField) statusText() string {
	st := getHotkeyStatus(f.action)
	if !st.failed() || !st.forChord(f.mods, f.key) {
		return ""
	}
	t := st.problem() + " Press Change to pick a different one."
	if hotkeysOwnedByDesktop {
		t = st.problem() + " Press the button above and set a key for LucidType there."
	}
	if d := st.detail(); d != "" {
		t += "\nDetails: " + d
	}
	return t
}

// refreshStatus shows or hides the registration line. Fyne thread.
func (f *hotkeyField) refreshStatus() {
	if hotkeysOwnedByDesktop {
		f.showChord() // the desktop may have changed the key
	}
	t := f.statusText()
	if f.catcher.listening {
		t = ""
	}
	f.status.SetText(wrapText(t, narrowHintWidth))
	setShown(f.status, t != "")
	f.laidOut()
}

func (f *hotkeyField) laidOut() {
	if f.onLayout != nil {
		f.onLayout()
	}
}

func (f *hotkeyField) startListening() {
	f.message.Hide()
	f.status.Hide()
	f.laidOut()
	f.label.SetText("Press the keys…  (Esc cancels)")
	f.button.Disable()
	f.choose.Disable()
	suspendHotkeys()
	f.catcher.listening = true
	f.catcher.held = map[string]bool{}
	f.catcher.seen = map[string]bool{}
	if w := f.win(); w != nil {
		w.Canvas().Focus(f.catcher)
	}
}

// stopListening ends listening mode (if on); msg (if any) is shown under
// the line.
func (f *hotkeyField) stopListening(msg string) {
	if f.catcher.listening {
		f.catcher.listening = false
		resumeHotkeys()
		f.button.Enable()
		f.choose.Enable()
		if w := f.win(); w != nil {
			w.Canvas().Unfocus()
		}
	}
	f.showChord()
	f.message.SetText(wrapText(msg, narrowHintWidth))
	setShown(f.message, msg != "")
	f.refreshStatus()
}

// record is called with a complete combination (pressed, or picked in
// Choose…).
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

// missedKeyMessage explains a listen that ended with only modifiers.
func missedKeyMessage(mods []string, why string) string {
	return "Only " + strings.Join(modLabels(mods), " + ") + " arrived: " + why +
		", so nothing was recorded. To set it anyway, press Choose… and pick the keys from the list."
}

// modLabels shows modifiers in the fixed order, as this OS names them.
func modLabels(mods []string) []string {
	var out []string
	for _, m := range AllowedModifiers {
		for _, h := range mods {
			if h == m {
				out = append(out, modifierLabel(m))
			}
		}
	}
	return out
}

// listeningLabel is the text while listening: the modifiers held so far.
func listeningLabel(held map[string]bool) string {
	var mods []string
	for m := range held {
		mods = append(mods, m)
	}
	if len(mods) == 0 {
		return "Press the keys…  (Esc cancels)"
	}
	return strings.Join(modLabels(mods), " + ") + " + …  (Esc cancels)"
}

// openChooser picks the chord from lists instead of the keyboard.
func (f *hotkeyField) openChooser() {
	w := f.win()
	if w == nil {
		return
	}
	checks := make([]*widget.Check, len(AllowedModifiers))
	var checkObjs []fyne.CanvasObject
	for i, m := range AllowedModifiers {
		checks[i] = widget.NewCheck(modifierLabel(m), nil)
		for _, have := range f.mods {
			if have == m {
				checks[i].SetChecked(true)
			}
		}
		checkObjs = append(checkObjs, checks[i])
	}
	keyLabels := make([]string, len(AllowedKeys))
	for i, k := range AllowedKeys {
		keyLabels[i] = hotkeyLabel(nil, k)
	}
	keySel := widget.NewSelect(keyLabels, nil)
	for i, k := range AllowedKeys {
		if strings.EqualFold(k, f.key) {
			keySel.SetSelectedIndex(i)
		}
	}
	content := container.NewVBox(
		widget.NewLabel("Hold these:"),
		container.NewHBox(checkObjs...),
		widget.NewLabel("and press:"),
		keySel,
	)
	d := dialog.NewCustomConfirm("Choose the "+hotkeyActionLabel(f.action)+" hotkey", "Use these keys", "Cancel", content,
		func(ok bool) {
			if !ok {
				return
			}
			var mods []string
			for i, m := range AllowedModifiers {
				if checks[i].Checked {
					mods = append(mods, m)
				}
			}
			i := keySel.SelectedIndex()
			if i < 0 {
				f.stopListening("Pick a key from the list too.")
				return
			}
			f.record(mods, AllowedKeys[i])
		}, w)
	d.Show()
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
	seen      map[string]bool // every modifier pressed during this listen
}

func newKeyCatcher(f *hotkeyField) *keyCatcher {
	c := &keyCatcher{field: f, held: map[string]bool{}, seen: map[string]bool{}}
	c.ExtendBaseWidget(c)
	return c
}

func (c *keyCatcher) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewWithoutLayout())
}

// Focusable: we only want focus while listening.
func (c *keyCatcher) FocusGained() {}
func (c *keyCatcher) FocusLost() {
	if !c.listening {
		return
	}
	// Clicking elsewhere cancels quietly. But if modifiers were already
	// down, the user was mid-press: say what happened instead of just
	// going quiet.
	if len(c.seen) > 0 {
		c.field.stopListening(missedKeyMessage(keys(c.seen), "LucidType's window lost the keyboard focus before the last key reached it"))
		return
	}
	c.field.stopListening("")
}

// keys lists a set's members.
func keys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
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
		c.seen[m] = true
		c.field.label.SetText(listeningLabel(c.held))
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
	m := modifierName(e.Name)
	if m == "" {
		return
	}
	delete(c.held, m)
	if !c.listening {
		return
	}
	if len(c.held) == 0 && len(c.seen) > 0 {
		// Every modifier is up again and no other key came: the last key
		// never reached this window. Say so instead of waiting silently.
		c.field.stopListening(missedKeyMessage(keys(c.seen), "the last key never reached LucidType's window"))
		return
	}
	c.field.label.SetText(listeningLabel(c.held))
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
