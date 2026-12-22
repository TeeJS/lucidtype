package main

// failures.go: failures that used to be a log line only. Each one now tells
// the user what happened and, where a setting is the fix, opens Settings on
// that tab (T.J.'s rule: take the user to the setting, never send them
// looking). A failure that repeats, like every chunk of one recording, is
// told at most once a minute.

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"fyne.io/fyne/v2"
)

const (
	failureSpeechDown   = "speech-down"
	failureSpeechNotSet = "speech-not-set"
	failureMic          = "mic"
	failurePaste        = "paste"
	failureConfig       = "config"
)

// failureQuiet is how long the same failure stays quiet after it was told.
const failureQuiet = time.Minute

var (
	failureMu   sync.Mutex
	failureLast = map[string]time.Time{}
	// failureNow, failureNoticeFn and failureOpenTabFn are seams for the tests.
	failureNow       = time.Now
	failureNoticeFn  func(title, text string, isError bool)
	failureOpenTabFn func(tab string)
)

func init() {
	failureNoticeFn = showTrayNotice
	failureOpenTabFn = openSettingsOnTab
}

// openSettingsOnTab opens Settings on the named tab. Safe from any goroutine.
func openSettingsOnTab(tab string) {
	OpenSettings()
	fyne.Do(func() { selectSettingsTab(tab) })
}

// tellFailure shows one notice for a failure and, when tab isn't "", opens
// Settings on that tab. It reports whether the user was told (false inside
// the quiet minute). Safe from any goroutine.
func tellFailure(key, title, text, tab string) bool {
	failureMu.Lock()
	now := failureNow()
	if last, ok := failureLast[key]; ok && now.Sub(last) < failureQuiet {
		failureMu.Unlock()
		return false
	}
	failureLast[key] = now
	failureMu.Unlock()

	failureNoticeFn(title, text, true)
	if tab != "" {
		failureMu.Lock()
		if failureHolds > 0 {
			// Text is still being pasted into the user's app: Settings would
			// take the keyboard focus and the rest would land in it. Wait.
			failureHeldTab = tab
			failureMu.Unlock()
			return true
		}
		failureMu.Unlock()
		failureOpenTabFn(tab)
	}
	return true
}

// failureHolds counts recordings whose text is still being pasted;
// failureHeldTab is the Settings tab waiting for them to finish.
var (
	failureHolds   int
	failureHeldTab string
)

// holdFailureSettings keeps Settings from opening until the returned func
// is called (when the recording's last piece has been pasted). The notice
// itself is never held.
func holdFailureSettings() (release func()) {
	failureMu.Lock()
	failureHolds++
	failureMu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			failureMu.Lock()
			failureHolds--
			tab := ""
			if failureHolds == 0 {
				tab, failureHeldTab = failureHeldTab, ""
			}
			failureMu.Unlock()
			if tab != "" {
				failureOpenTabFn(tab)
			}
		})
	}
}

// tellSpeechNotSetUp: the dictation hotkey was pressed with no speech server
// entered, so nothing can be typed.
func tellSpeechNotSetUp() {
	text := "No speech server is set up, so nothing was typed. Settings opens when you stop, so you can enter it."
	if localSpeechChosen() {
		text = localSpeechNotSetUpText()
	}
	tellFailure(failureSpeechNotSet, "LucidType can't hear you yet", text, "Dictation")
}

// tellSpeechFailed: the speech server (or Apple speech) didn't answer for a
// piece of what was said.
func tellSpeechFailed() {
	text := "The speech server didn't answer, so part of what you said wasn't typed. Settings opens when you stop, so you can check it."
	if localSpeechChosen() {
		text = "Speech-to-text on this PC failed, so part of what you said wasn't typed. Settings opens when you stop, so you can check it."
	}
	tellFailure(failureSpeechDown, "LucidType couldn't transcribe that", text, "Dictation")
}

// tellMicFailed: the microphone stopped or failed during a recording.
func tellMicFailed(err error) {
	tellFailure(failureMic, "LucidType lost the microphone",
		fmt.Sprintf("The recording failed (%v), so some of what you said may be missing. Settings opens next, so you can check the microphone.", err), "Audio")
}

// tellPasteFailed: the text could not be pasted. onClipboard says whether it
// got as far as the clipboard, so the user can paste it by hand.
func tellPasteFailed(onClipboard bool) {
	if pasteFailuresToldByOS {
		return
	}
	text := "LucidType couldn't put the text on the clipboard, so it wasn't pasted. Try again."
	if onClipboard {
		text = "LucidType couldn't press " + pasteKeyName + " for you. The text is on the clipboard: press " + pasteKeyName + " to paste it."
	}
	tellFailure(failurePaste, "LucidType couldn't paste", text, "")
}

// ---- a settings file that can't be read ----

// configLoadProblem is set by LoadConfig when config.json exists but can't
// be parsed. LucidType then runs on default settings; brokenConfigCopy is
// where the unreadable file was copied, so a later Save can't destroy it.
var (
	configLoadProblem string
	brokenConfigCopy  string
)

// keepBrokenConfig copies an unreadable config.json beside itself, named
// with the time, and remembers the problem for tellConfigProblem.
func keepBrokenConfig(path string, data []byte, parseErr error) {
	configLoadProblem = parseErr.Error()
	copyPath := path + ".unreadable-" + failureNow().Format("20060102-150405")
	if err := os.WriteFile(copyPath, data, 0o600); err != nil {
		log.Printf("config: couldn't keep a copy of the unreadable file: %v", err)
		return
	}
	brokenConfigCopy = copyPath
	log.Printf("config: kept the unreadable file as %s", copyPath)
}

// configProblemText is the notice for a settings file that couldn't be read.
func configProblemText() string {
	text := "LucidType couldn't read its settings file, so it started with the default settings. "
	if brokenConfigCopy != "" {
		// The file name only: a full path doesn't fit in a tray notice.
		text += "Your old file was kept beside it as " + filepath.Base(brokenConfigCopy) + ". "
	}
	return text + "Opening Settings so you can set things up again."
}

// tellConfigProblem runs once the tray is up. No-op when the file was fine.
func tellConfigProblem() {
	if configLoadProblem == "" {
		return
	}
	tellFailure(failureConfig, "LucidType's settings couldn't be read", configProblemText(), "Dictation")
}

// noticeThenSettings shows a notice and opens Settings on tab, waiting for
// any recording in progress to finish first (see holdFailureSettings).
// For notices that used to say "in Settings → Audio" and leave it there.
func noticeThenSettings(title, text string, isError bool, tab string) {
	failureNoticeFn(title, text, isError)
	failureMu.Lock()
	if failureHolds > 0 {
		failureHeldTab = tab
		failureMu.Unlock()
		return
	}
	failureMu.Unlock()
	failureOpenTabFn(tab)
}
