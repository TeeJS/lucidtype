// Package main is the lucidtype entry point.
//
// Milestone 5 (MVP-complete) scope: while Ctrl+` is held, capture mic audio
// (recorder.go); on release, send the PCM to the Wyoming whisper server
// (transcriber.go), then paste the resulting text into the active window
// (paster.go). The captured audio is still also written to test.wav for
// sanity-checking on next-time-at-keyboard debug sessions.
//
// Endpoint and language come from config.json (loaded at startup, falls
// back to compiled defaults if missing).
//
// We log to a file (not stdout) because the app is built with `-H windowsgui`,
// which suppresses the console window. Anything written to stdout/stderr in
// such a build is silently dropped, so file logging is the only way to see
// what the program is doing.
package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

// appConfig holds the runtime configuration as an atomically-swappable
// pointer. The settings dialog replaces it (via applyConfigChange) from its
// own goroutine, while the recorder, transcriber, and indicator goroutines
// read it concurrently. atomic.Pointer makes that hand-off safe — a reader
// always sees either the old Config or the new one in full, never a torn
// half-updated struct, and we don't need a mutex. Readers must go through
// currentConfig() to take a consistent snapshot.
var appConfig atomic.Pointer[Config]

// currentConfig returns a by-value snapshot of the live configuration. Safe
// to call from any goroutine: the swap in applyConfigChange is atomic, and
// the returned copy is the caller's own — its fields won't change underneath
// them even if a new config is stored a moment later.
func currentConfig() Config {
	return *appConfig.Load()
}

// configExisted tracks whether config.json was present at startup. The
// settings GUI uses this to auto-open on first run (when false).
var configExisted bool

func main() {
	setupLogging()
	// Before any window exists: ask for sharp rendering on scaled displays
	// (see platform_windows.go for why this moved out of the manifest).
	setProcessDPIAware()
	log.Print("lucidtype starting")
	if !acquireSingleInstance(configPath()) {
		log.Print("another LucidType is already running with this config; exiting")
		showAlreadyRunning()
		return
	}
	cfg, cfgPath, existed := LoadConfig()
	appConfig.Store(&cfg)
	configExisted = existed
	if !configExisted {
		cfg.SetupPending = true // ui_setup.go opens and clears it
		appConfig.Store(&cfg)
		// First run: write the defaults to disk so the user has a file
		// to inspect/edit and to anchor the settings GUI's auto-open
		// behavior. Failure to write is logged but non-fatal.
		// (A new Mac picks Apple speech here when it can; no-op on Windows.)
		platformFirstRunDefaults(&cfg)
		appConfig.Store(&cfg)
		if err := cfg.Save(); err != nil {
			log.Printf("config: first-run save failed: %v", err)
		} else {
			log.Printf("config: wrote default config to %s (first run)", cfgPath)
		}
	}
	log.Printf("config: endpoint=%s language=%s hotkey=%s silenceMs=%d (from %s)",
		cfg.Endpoint(),
		cfg.Language,
		HotkeyDisplay(cfg.HotkeyModifiers, cfg.HotkeyKey),
		cfg.SilenceDurationMs,
		cfgPath,
	)
	log.Printf("cleanup: hotkey=%s endpoint=%s model=%s reasoning=%v configured=%v",
		HotkeyDisplay(cfg.CleanupHotkeyModifiers, cfg.CleanupHotkeyKey),
		cfg.CleanerEndpoint,
		cfg.CleanerModel,
		cfg.CleanerEnableReasoning,
		cfg.CleanerConfigured(),
	)
	log.Printf("rewrite: hotkey=%s endpoint=%s model=%s style=%s configured=%v",
		HotkeyDisplay(cfg.RewriteHotkeyModifiers, cfg.RewriteHotkeyKey),
		cfg.RewriteEndpoint,
		cfg.RewriteModel,
		cfg.RewriteStyle,
		cfg.RewriteConfigured(),
	)
	// Hand the main goroutine to Fyne: the tray, the windows and the hotkey
	// loops all start from runUI (ui_app.go), which returns when the user
	// picks Quit.
	// The speech engine that runs inside LucidType (Apple speech on a Mac;
	// nothing on Windows, where speech always goes to the Whisper server).
	startSpeechEngine(cfg)
	// Start the kept-open Claude now, so the first cleanup is already fast
	// (Windows only, and only if Cleanup or Rewrite uses Claude).
	syncKeptClaude(cfg)
	startWarmMic()
	pruneHistory()
	keepLogTrimmed()
	runUI()
	unmuteSound() // quitting in the middle of a recording
	stopKeptClaude()
	stopSpeechEngine()
}

// setupLogging redirects Go's default logger to %LOCALAPPDATA%\lucidtype\debug.log.
//
// %LOCALAPPDATA% (typically C:\Users\<you>\AppData\Local) is the standard
// Windows location for per-user, non-roaming application data. Unlike
// %APPDATA%, it doesn't sync to other machines or to OneDrive, so log files
// stay local and don't bloat your cloud storage.
//
// If anything goes wrong here (env var missing, disk full, permissions), we
// silently fall back to the default logger destination (stderr, which in a
// `-H windowsgui` build goes nowhere). That's a known limitation of GUI-only
// Windows binaries — there's no good place to surface bootstrap errors.
// We'll address it later if it ever bites us; for now, "no logs" is an
// acceptable failure mode for milestone 2.
func setupLogging() {
	dir := logDir() // %LOCALAPPDATA%\lucidtype, or ~/Library/Logs/LucidType on a Mac
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return
	}
	logPath := filepath.Join(dir, "debug.log")
	// Appended to, so a run adds to the file; old lines are trimmed by age
	// (logfile.go).
	f, err := openLogFile(logPath)
	if err != nil {
		return
	}
	theLog = f
	log.SetOutput(f)
	// LstdFlags = date + seconds. Lmicroseconds gives us sub-second precision,
	// useful when reasoning about hotkey timing later.
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
}

// applyConfigChange swaps the running config to next. Server/language/
// notification settings take effect immediately because all the code
// paths that consume them read appConfig fresh on each operation
// (transcribe, indicator). The hotkey, by contrast, was registered with
// Win32 once at startup and the press loop is blocked on the old object's
// channels — changing the chord requires a restart. The settings GUI
// surfaces this caveat in its layout, so we don't duplicate the warning
// here.
func applyConfigChange(next Config) {
	old := currentConfig()
	oldHotkey := HotkeyDisplay(old.HotkeyModifiers, old.HotkeyKey)
	newHotkey := HotkeyDisplay(next.HotkeyModifiers, next.HotkeyKey)
	appConfig.Store(&next)
	speechEngineChanged(old, next) // start/stop/restart Apple speech (Mac only)
	if old.LogKeepDays != next.LogKeepDays {
		go trimLog() // not on Fyne's thread: the file can be large
	}
	syncKeptClaude(next) // start/stop/replace the kept-open Claude to match
	log.Printf("config updated: endpoint=%s language=%s hotkey=%s silenceMs=%d notify(color=%v beep=%v)",
		next.Endpoint(), next.Language, newHotkey, next.SilenceDurationMs,
		next.NotifyColorChange, next.NotifyBeep)
	if oldHotkey != newHotkey {
		log.Printf("hotkey changed (%s → %s)", oldHotkey, newHotkey)
	}
	reregisterChangedHotkeys(old, next)
	if old.DictationMode != next.DictationMode {
		trayModeChanged() // keep the tray submenu's tick in step
	}
}

// registerHotkey registers the user-configured push-to-talk chord as a
// global hotkey and reports debounced press/release events to the log.
//
// Modifier/key values come from appConfig (see config.go) and get parsed
// via the lookup tables in hotkeymap.go. Default chord is Ctrl+Space
// (DefaultConfig). It was Ctrl+` until 0.3.1; that is the terminal key in
// Claude and VS Code. Ctrl+Space has its own cost: while LucidType runs,
// Excel's column-select and VS Code's autocomplete on that chord don't fire.
// T.J. chose it knowing that (2026-12-11); the hotkey is one click to change.
//
// Why a debounce window: under the hood, golang.design/x/hotkey calls Win32's
// RegisterHotKey, which causes WM_HOTKEY messages to be re-posted at the
// keyboard auto-repeat rate (~10ms apart on default settings) while the chord
// is held. The library detects "release" by polling GetAsyncKeyState after
// each WM_HOTKEY, which produces a spurious UP→DOWN pair on every repeat
// cycle. Without debouncing, holding the chord for 2 seconds produces ~200
// fake press cycles instead of one continuous press — disastrous for
// push-to-talk semantics.
//
// The debounce: only the first DOWN of a press burst and the last UP of that
// burst are reported. We do this by waiting `debounceWindow` after each UP
// to see if another DOWN follows. If one does, it was auto-repeat noise; if
// it doesn't, the release is real.
func registerHotkey(stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	// 80ms comfortably exceeds the keyboard auto-repeat interval (default
	// Windows repeat rate is ~30/sec = 33ms; max-fast is around 30ms). If a
	// user is genuinely tapping the chord faster than 12 times per second to
	// trigger separate press cycles, they will be merged — acceptable trade.
	const debounceWindow = 80 * time.Millisecond

	// Snapshot the config once: this loop serves one chord. A changed chord
	// is applied by stopping this loop and starting a new one (hotkeys.go).
	cfg := currentConfig()
	hk := claimHotkey(hotkeyActionDictation, cfg.HotkeyModifiers, cfg.HotkeyKey)
	if hk == nil {
		return
	}

	for {
		// Wait for the first DOWN that starts a press cycle. Which flow runs
		// depends on the live Dictation mode setting (read per press, so a
		// change in Settings or the tray applies on the next press):
		//   - Live at pauses: classic push-to-talk — record while held,
		//     paste at each pause, stop on release.
		//   - LucidType window: a continuous capture session into the
		//     dictation window, then the review window.
		//   - Hands-free (raw / polished): press to start, press again
		//     to stop, one paste (pill.go).
		if !waitPressOrStop(hk, stop) {
			return
		}
		switch currentConfig().DictationMode {
		case dictationModeWindow:
			runContinuousDictation(hk, debounceWindow)
		case dictationModePill, dictationModePillPolished:
			runPillDictation(hk, debounceWindow)
		default:
			runPushToTalk(hk, debounceWindow)
		}
	}
}

// waitForRelease consumes the auto-repeat WM_HOTKEY storm of a held press and
// returns once the chord is genuinely released — i.e. an UP that ISN'T
// followed by another DOWN within debounceWindow. Shared by both dictation
// flows (and the toggle-off detection in the continuous one).
func waitForRelease(hk *platformHotkey, debounceWindow time.Duration) {
	for {
		<-hk.Keyup()
		timer := time.NewTimer(debounceWindow)
		select {
		case <-hk.Keydown():
			// Auto-repeat blip — key is still held. Keep waiting.
			if !timer.Stop() {
				<-timer.C
			}
		case <-timer.C:
			return
		}
	}
}

// runPushToTalk is the classic dictation flow: record while the chord is held,
// transcribe chunks as VAD reports pauses, paste each at the cursor, and stop
// on release. Unchanged behavior from before the dictation-window feature.
func runPushToTalk(hk *platformHotkey, debounceWindow time.Duration) {
	log.Print("hotkey DOWN — recording started")
	// A notice that opens Settings (mic not found, too quiet, server down)
	// waits until this recording is typed out, so Settings can't take the focus.
	defer holdFailureSettings()()
	startRecordingIndicator()
	rec := StartChunkedRecording(currentConfig().SilenceDurationMs)
	consumerDone := startStreamingConsumer(rec)

	waitForRelease(hk, debounceWindow)
	time.Sleep(releaseTail) // the last word is often still being said

	// Genuine release: stop the recorder, then wait for the consumer to finish
	// transcribing + pasting every chunk before accepting the next press, so a
	// new dictation can't race with in-flight pastes.
	pcm, err := rec.Stop()
	stopRecordingIndicator()
	if err != nil {
		log.Printf("recording failed: %v", err)
		tellMicFailed(err)
	}
	<-consumerDone
	// test.wav is a capture-debugging aid (off by default; gated by the
	// LUCIDTYPE_DEBUG_WAV env var) — writing every dictation to disk is
	// wasteful and a privacy footgun.
	if os.Getenv("LUCIDTYPE_DEBUG_WAV") != "" {
		saveCapturedWAV(pcm)
	}
}

// runContinuousDictation is the "Dictate in LucidType" flow: open the capture
// window, listen continuously (NOT push-to-talk) until the user clicks "Done
// Dictating", closes the window, or presses the hotkey again, then hand the
// captured text to the review window. On Apply we put the result on the
// clipboard (so a mis-focus is recoverable) and paste it at the cursor in the
// app that was focused when dictation began.
func runContinuousDictation(hk *platformHotkey, debounceWindow time.Duration) {
	// Capture the source window BEFORE our window steals focus, so the final
	// paste lands where the user started.
	src := captureSourceApp()

	sess, err := openDictSession()
	if err != nil {
		log.Printf("dictation window: open failed: %v", err)
		return
	}
	log.Print("hotkey DOWN — continuous dictation session started")
	releaseSettings := holdFailureSettings() // until the recording is stopped and drained
	defer releaseSettings()
	startRecordingIndicator()
	rec := StartChunkedRecording(currentConfig().SilenceDurationMs)
	consumerDone := startDictConsumer(rec, sess)

	// Consume THIS press's hold/release so the next genuine press is the
	// toggle-off, then wait for the stop signal: a second press, or the
	// window's Done button / X.
	waitForRelease(hk, debounceWindow)
	select {
	case <-hk.Keydown():
		log.Print("dictation: hotkey toggle — finishing session")
		waitForRelease(hk, debounceWindow)
	case <-sess.Done():
		log.Print("dictation: Done/close — finishing session")
	}

	// Stop capture and drain the consumer before reading the final text.
	time.Sleep(releaseTail)
	pcm, err := rec.Stop()
	stopRecordingIndicator()
	if err != nil {
		log.Printf("recording failed: %v", err)
		tellMicFailed(err)
	}
	<-consumerDone
	if os.Getenv("LUCIDTYPE_DEBUG_WAV") != "" {
		saveCapturedWAV(pcm)
	}

	text := trimDictation(sess.text())
	sess.close()
	rememberDictation(text)
	if text == "" {
		log.Print("dictation: nothing captured; not opening review")
		return
	}

	// Hand off to the review window, defaulting to Cleanup. It gates the
	// output (original vs. proposed, style switch, Apply/Cancel) exactly like
	// the cleanup/rewrite flows.
	//
	// Run it on a goroutine so THIS one keeps watching the dictation hotkey:
	// while review is open, the same hotkey drives the final step — a press
	// triggers Apply (advancing the pipeline) — instead of falling through to
	// start a competing dictation session (which used to open a stray window
	// under the review). Apply / Cancel (Esc) still work by click.
	type reviewResult struct {
		applied bool
		edited  string
	}
	resCh := make(chan reviewResult, 1)
	go func() {
		applied, edited := showReviewWindow(text, "cleanup", transformFor(appTitle(src)), src)
		resCh <- reviewResult{applied, edited}
	}()

	var res reviewResult
watch:
	for {
		select {
		case res = <-resCh:
			break watch
		case <-hk.Keydown():
			waitForRelease(hk, debounceWindow)
			// Drive Apply. If the window isn't ready yet (rare open race),
			// the press is absorbed here — crucially it does NOT start a new
			// dictation session.
			requestReviewApply()
		}
	}

	if !res.applied {
		recordDictation(text, "")
		log.Print("dictation: review cancelled; nothing pasted")
		return
	}
	edited := strings.TrimSpace(res.edited)
	if edited != "" {
		lead, trail := edgeWhitespace(text) // line breaks asked for by voice
		edited = lead + edited + trail
	}
	recordDictation(text, edited)
	if edited == "" {
		return
	}
	// Clipboard FIRST so the text survives even if the paste misfires, THEN
	// restore focus and paste at the cursor. The old clipboard comes back only
	// if the user asked for that, and only after a paste that worked.
	held := holdClipboard()
	if err := writeClipboardText(withTrailingSpace(edited)); err != nil {
		log.Printf("dictation: clipboard write failed: %v", err)
	}
	restoreSourceApp(src)
	if clipboardOnly() {
		// Clipboard-only mode (macOS): the text is on the clipboard; the
		// user pastes it.
		noticeClipboardReady()
		log.Printf("dictation: %d chars on the clipboard (clipboard mode)", len(edited))
		return
	}
	time.Sleep(100 * time.Millisecond) // let focus/caret settle before pasting
	if err := sendCtrlVAfterRelease(); err != nil {
		log.Printf("dictation: paste failed (text is on the clipboard): %v", err)
	} else {
		held.restoreAfterPaste()
		pressEnterAfterPaste()
	}
	log.Printf("dictation: applied %d chars", len(edited))
}

// registerCleanupHotkey registers the cleanup chord (default Ctrl+Shift+`) as
// its own global hotkey and runs a cleanup pass on each genuine press.
//
// Unlike dictation's push-to-talk hold, cleanup is a *tap*: one action per
// press, not "while held." We still have to cope with the same auto-repeat
// WM_HOTKEY storm registerHotkey documents — Win32 re-posts WM_HOTKEY at the
// keyboard repeat rate while the chord is held — so we debounce to ensure a
// single press triggers exactly one cleanup.
//
// The cleanup itself runs on its own goroutine (go runCleanup) so the
// multi-second network round-trip doesn't stall this loop's draining of the
// auto-repeat events; runCleanup single-flights, so a second trigger during a
// run is harmlessly dropped.
func registerCleanupHotkey(stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	const debounceWindow = 80 * time.Millisecond

	cfg := currentConfig()
	hk := claimHotkey(hotkeyActionCleanup, cfg.CleanupHotkeyModifiers, cfg.CleanupHotkeyKey)
	if hk == nil {
		return
	}

	for {
		if !waitPressOrStop(hk, stop) {
			return
		}
		log.Print("cleanup hotkey DOWN — running cleanup")
		go runCleanup()

		// Drain the auto-repeat UP/DOWN pairs until a genuine release (an UP
		// not followed by another DOWN within debounceWindow), so holding the
		// chord doesn't fire cleanup repeatedly.
	drain:
		for {
			<-hk.Keyup()
			timer := time.NewTimer(debounceWindow)
			select {
			case <-hk.Keydown():
				if !timer.Stop() {
					<-timer.C
				}
			case <-timer.C:
				break drain
			}
		}
	}
}

// registerRewriteHotkey registers the rewrite chord (default Ctrl+Alt+`) on
// its own independent event loop and runs a rewrite on each genuine press,
// using whichever style is currently selected (config/Settings). Same tap +
// auto-repeat-debounce behavior as the cleanup hotkey.
func registerRewriteHotkey(stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	const debounceWindow = 80 * time.Millisecond

	cfg := currentConfig()
	hk := claimHotkey(hotkeyActionRewrite, cfg.RewriteHotkeyModifiers, cfg.RewriteHotkeyKey)
	if hk == nil {
		return
	}

	for {
		if !waitPressOrStop(hk, stop) {
			return
		}
		log.Print("rewrite hotkey DOWN — running rewrite")
		go runRewrite()

		// Drain auto-repeat UP/DOWN pairs until a genuine release, so one press
		// fires one rewrite.
	drain:
		for {
			<-hk.Keyup()
			timer := time.NewTimer(debounceWindow)
			select {
			case <-hk.Keydown():
				if !timer.Stop() {
					<-timer.C
				}
			case <-timer.C:
				break drain
			}
		}
	}
}

// registerPasteLastHotkey registers the "paste last" chord (default
// Ctrl+Alt+V): one press pastes the last dictation again. Unlike the others it
// waits for the release first, so the paste isn't typed into held keys.
func registerPasteLastHotkey(stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	const debounceWindow = 80 * time.Millisecond

	cfg := currentConfig()
	hk := claimHotkey(hotkeyActionPasteLast, cfg.PasteLastHotkeyModifiers, cfg.PasteLastHotkeyKey)
	if hk == nil {
		return
	}

	for {
		if !waitPressOrStop(hk, stop) {
			return
		}
		log.Print("paste last hotkey DOWN")
		waitForRelease(hk, debounceWindow)
		pasteLast()
	}
}

// pressEnterAfterPaste presses Enter after a dictation, if the user asked for
// that. Call it only after a paste that worked.
func pressEnterAfterPaste() {
	if !currentConfig().PressEnterAfterPaste || clipboardOnly() {
		return
	}
	pressEnterNow()
}

// pressEnterNow presses Enter after a paste, whatever the setting says.
func pressEnterNow() {
	if clipboardOnly() {
		return
	}
	time.Sleep(150 * time.Millisecond) // let the app take the paste first
	if err := sendEnter(); err != nil {
		log.Printf("press Enter failed: %v", err)
	}
}

// pasteLast pastes the last dictation at the cursor.
func pasteLast() {
	text := lastDictationText()
	if text == "" {
		showTrayNotice("LucidType", "There's nothing to paste yet.", false)
		return
	}
	if clipboardOnly() {
		if err := writeClipboardText(text); err != nil {
			log.Printf("paste last: clipboard write failed: %v", err)
			return
		}
		noticeClipboardReady()
		return
	}
	if err := pasteWith(withTrailingSpace(text), sendCtrlVAfterRelease); err != nil {
		log.Printf("paste last failed: %v", err)
		tellPasteFailed(!strings.HasPrefix(err.Error(), "set clipboard"))
	}
}

// copyLast is the tray's version: a click on the tray takes the focus away
// from the app being typed into, so it copies instead of pasting.
func copyLast() {
	text := lastDictationText()
	if text == "" {
		showTrayNotice("LucidType", "There's nothing to copy yet.", false)
		return
	}
	copyForUser(text)
}

// copyForUser puts text on the clipboard and says so.
func copyForUser(text string) {
	if err := writeClipboardText(text); err != nil {
		log.Printf("copy: clipboard write failed: %v", err)
		showTrayNotice("LucidType", "Couldn't put it on the clipboard. Try again.", true)
		return
	}
	showTrayNotice("LucidType", "Copied. Press "+pasteKeyName+" where you want it.", false)
}

// saveCapturedWAV writes the captured PCM bytes to test.wav in
// %LOCALAPPDATA%\lucidtype\, alongside debug.log. We log the byte count,
// the implied duration, and the full path so the user can find and play
// back the file to sanity-check the capture.
//
// Only called when LUCIDTYPE_DEBUG_WAV is set (see the call site) — it's a
// debugging aid, not something that should run on every dictation.
func saveCapturedWAV(pcm []byte) {
	dir := dataDir() // %LOCALAPPDATA%\lucidtype, or ~/Library/Application Support/LucidType
	if dir == "" {
		log.Printf("LOCALAPPDATA not set; can't save WAV")
		return
	}
	path := filepath.Join(dir, "test.wav")
	if err := writeWAV(path, pcm, captureSampleRate, captureChannels, captureBitsPerSample); err != nil {
		log.Printf("WAV write failed: %v", err)
		return
	}
	// Duration = bytes / (sampleRate * blockAlign).
	// blockAlign = channels * bitsPerSample/8 = 1 * 2 = 2.
	durSec := float64(len(pcm)) / float64(captureSampleRate*uint32(captureChannels*captureBitsPerSample/8))
	log.Printf("hotkey UP — recorded %d bytes (%.2fs) → %s", len(pcm), durSec, path)
}

// startStreamingConsumer wires a ChunkedRecorder's output up to whisper
// and the paste queue. Returns a channel that closes once every chunk
// has been transcribed AND pasted (or skipped on error). The hotkey loop
// blocks on this channel after rec.Stop() so the next press can't race
// with an in-flight paste.
//
// Concurrency model:
//
//	recorder ───chunks───▶ this goroutine
//	                           │ spawns one transcribe goroutine per chunk
//	                           ▼
//	                       transcribe (parallel)
//	                           │ submits result with seq number
//	                           ▼
//	                       orderedPaster (single goroutine, in-order pastes)
//
// Transcribes run in parallel because whisper is the slow step and we
// want to pipeline as much as possible. The orderedPaster reassembles
// in seq order so chunk 2's text never lands before chunk 1's, even if
// chunk 2 finished transcribing first.
func startStreamingConsumer(rec *ChunkedRecorder) <-chan struct{} {
	done := make(chan struct{})

	// One snapshot for the whole session — a recording is short and the
	// endpoint/language won't meaningfully change mid-utterance.
	cfg := currentConfig()

	if !speechConfigured(cfg) {
		// Drain chunks but don't try to transcribe — log once and bail.
		go func() {
			defer close(done)
			defer holdFailureSettings()() // Settings opens once the key is released
			logged := false
			for range rec.Chunks() {
				if !logged {
					log.Print("transcribe skipped: no speech server is set up")
					tellSpeechNotSetUp() // was log-only: the user talked and nothing happened
					logged = true
				}
			}
		}()
		return done
	}

	go func() {
		defer close(done)
		// A failure's Settings window waits until the last piece is pasted,
		// so it can't take the focus from the app being typed into.
		defer holdFailureSettings()()
		// Serial, in-order transcription. The recorder delivers chunks on its
		// channel already in seq order; we transcribe and paste each one before
		// moving to the next. This is deliberate:
		//   - ONE Wyoming connection at a time. faster-whisper serves a single
		//     session per connection; firing many parallel connections (the old
		//     design) made the server cross/drop/time-out responses — that was
		//     the cause of the dropped, duplicated, and reordered text.
		//   - In seq order by construction, so there is nothing to reassemble.
		// Words still appear at each pause as you talk — just reliably now.
		pasted, failed := 0, false
		// Clipboard-only mode (macOS, the user's choice; always false on
		// Windows): no keystrokes. The clipboard collects the whole
		// recording, and one notice at the end says "press Cmd+V".
		clipOnly := clipboardOnly()
		collected := ""
		spaceAfter := false // our last paste ended in a space we added
		var heard []string  // the whole recording, for the history
		defer func() { recordDictation(joinPieces(heard), "") }()
		for chunk := range rec.Chunks() {
			text, ok, err := transcribeChunkErr(cfg, chunk)
			if err != nil {
				failed = true
				tellSpeechFailed() // once a minute, not once per chunk
			}
			if !ok {
				continue
			}
			heard = append(heard, text)
			// A trailing space keeps the next piece, or the next dictation,
			// from being glued onto this one.
			text = withTrailingSpace(text)
			// "comma" said after a pause belongs to the word already pasted,
			// so take back the space that followed it.
			if spaceAfter && strings.HasPrefix(text, ",") {
				if clipOnly {
					collected = strings.TrimSuffix(collected, " ")
				} else if err := sendBackspace(); err != nil {
					log.Printf("chunk %d: couldn't remove the space before a comma: %v", chunk.Seq, err)
				}
			}
			ended := strings.HasSuffix(text, " ")
			spaceAfter = false // until this piece has really arrived
			if clipOnly {
				if err := writeClipboardText(collected + text); err != nil {
					log.Printf("chunk %d clipboard write failed: %v", chunk.Seq, err)
					tellPasteFailed(false)
					continue
				}
				collected += text
				spaceAfter = ended
				pasted++
				continue
			}
			if err := Paste(text); err != nil {
				log.Printf("chunk %d paste failed: %v", chunk.Seq, err)
				// "set clipboard" failed before anything was copied; any other
				// failure left the text on the clipboard for a manual paste.
				failed = true
				tellPasteFailed(!strings.HasPrefix(err.Error(), "set clipboard"))
				continue
			}
			spaceAfter = ended
			pasted++
		}
		if clipOnly && pasted > 0 {
			noticeClipboardReady()
		} else if pasted > 0 && !failed {
			pressEnterAfterPaste() // only when the whole recording arrived
		}
	}()

	return done
}

// startDictConsumer is the consumer for the continuous "Dictate in LucidType"
// flow: same serial, in-order transcription as startStreamingConsumer, but
// each accepted fragment is appended to the capture window instead of pasted.
// Returns a channel closed once every chunk has been processed.
func startDictConsumer(rec *ChunkedRecorder, sess *dictSession) <-chan struct{} {
	done := make(chan struct{})
	cfg := currentConfig()

	if !speechConfigured(cfg) {
		go func() {
			defer close(done)
			defer holdFailureSettings()() // Settings opens once the key is released
			logged := false
			for range rec.Chunks() {
				if !logged {
					log.Print("transcribe skipped: no speech server is set up")
					tellSpeechNotSetUp() // was log-only: the user talked and nothing happened
					logged = true
				}
			}
		}()
		return done
	}

	go func() {
		defer close(done)
		defer holdFailureSettings()()
		for chunk := range rec.Chunks() {
			text, ok, err := transcribeChunkErr(cfg, chunk)
			if err != nil {
				tellSpeechFailed()
			}
			if ok {
				sess.append(text)
			}
		}
	}()
	return done
}

// transcribeChunk runs one chunk through whisper and applies the shared
// accept/reject rules: drop transcribe errors, empties, and silence
// hallucinations. Returns the cleaned transcript and true if it should be
// used, or ("", false) to skip. Shared by both dictation consumers.
func transcribeChunk(cfg Config, chunk Chunk) (string, bool) {
	text, ok, _ := transcribeChunkErr(cfg, chunk)
	return text, ok
}

// transcribeChunkErr is transcribeChunk that also reports a speech-server
// failure (as opposed to a chunk that was merely empty or a hallucination),
// so the helper pill can tell the user the server stopped responding.
func transcribeChunkErr(cfg Config, chunk Chunk) (string, bool, error) {
	start := time.Now()
	text, err := Transcribe(speechEndpoint(cfg), cfg.Language, chunk.PCM)
	elapsed := time.Since(start)
	if err != nil {
		log.Printf("chunk %d transcribe failed (%.2fs): %v", chunk.Seq, elapsed.Seconds(), err)
		return "", false, err
	}
	text = strings.TrimSpace(text)
	log.Printf("chunk %d transcript (%.2fs, %d bytes audio): %q",
		chunk.Seq, elapsed.Seconds(), len(chunk.PCM), text)
	if text == "" {
		return "", false, nil
	}
	if isLikelyHallucination(text) {
		log.Printf("chunk %d skipped (likely silence hallucination): %q", chunk.Seq, text)
		return "", false, nil
	}
	text = tidyTranscript(applyTerms(unglueCause(text), cfg.Terms), cfg)
	return text, text != "", nil // "" = nothing but "um"
}

// isLikelyHallucination lives in noisegate.go (ported from Bedrock Panel).
