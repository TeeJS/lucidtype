// transform_notice.go: telling the user about a Cleanup or Rewrite that
// WORKED, but not the way they set it up.
//
// The one case so far: the Codex model saved in Settings was refused, so
// Codex's own default model answered instead. The text is still good, so
// this is not an error and nothing is held back. But the user should know,
// and (T.J.'s rule: take the user to the setting, never send them looking)
// the notice comes with a way straight to the setting:
//   - Review window open: a line under the style buttons, with a button that
//     opens Settings on the right tab.
//   - No review window (hands-free dictation pastes without one): a tray
//     notice, then Settings opens on that tab once the paste is done.
package main

import (
	"fmt"
	"sync"
)

// transformNotice is one such notice.
type transformNotice struct {
	Key    string // names this notice, so the tray one is shown once, not every time
	Title  string // tray notice title
	Text   string // what happened, one short sentence
	Button string // label of the review window's button
	Tab    string // the Settings tab that holds the setting
}

var (
	transformNoticeMu sync.Mutex
	// transformNoticeSink is the open review window's "show this" function,
	// or nil when no review window is open.
	transformNoticeSink func(transformNotice)
	// transformNoticeFallback is where a notice goes with no review window.
	// A variable so the tests can watch it.
	transformNoticeFallback = tellTransformNoticeOnce
	// transformNoticeTold holds the keys already shown as a tray notice.
	transformNoticeTold = map[string]bool{}
)

// tellTransformNoticeOnce shows a tray notice and then opens Settings on the
// notice's tab (after any paste in progress, see noticeThenSettings). The
// result was fine, so this happens once for each key until LucidType is
// restarted: opening Settings after every dictation would only get in the
// way.
func tellTransformNoticeOnce(n transformNotice) {
	transformNoticeMu.Lock()
	told := transformNoticeTold[n.Key]
	transformNoticeTold[n.Key] = true
	transformNoticeMu.Unlock()
	if told {
		return
	}
	noticeThenSettings(n.Title, n.Text+" Settings opens next, so you can pick another.", false, n.Tab)
}

// setTransformNoticeSink is called by the review window when it opens (with
// its show function) and when it closes (with nil).
func setTransformNoticeSink(fn func(transformNotice)) {
	transformNoticeMu.Lock()
	transformNoticeSink = fn
	transformNoticeMu.Unlock()
}

// postTransformNotice delivers a notice. Safe from any goroutine.
func postTransformNotice(n transformNotice) {
	transformNoticeMu.Lock()
	sink := transformNoticeSink
	transformNoticeMu.Unlock()
	if sink != nil {
		sink(n)
		return
	}
	transformNoticeFallback(n)
}

// codexDefaultModelNotice: the saved Codex model was refused and Codex's own
// default answered. tab is "Cleanup" or "Rewrite".
func codexDefaultModelNotice(model, tab string) transformNotice {
	return transformNotice{
		Key:    "codex-model:" + tab + ":" + model,
		Title:  "LucidType used Codex's default model",
		Text:   fmt.Sprintf("Codex refused the model %q, so its own default model was used.", model),
		Button: "Choose a Codex model",
		Tab:    tab,
	}
}
