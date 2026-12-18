//go:build darwin

// speech_darwin.go: Apple speech on a Mac. LucidType ships a small helper
// (lucidtype-speech, in the app bundle) that turns Apple's built-in speech
// recognition into a local Wyoming server on 127.0.0.1 — the same protocol
// the Whisper server speaks. So when config.json says speech_engine "apple",
// dictation simply sends its audio to the helper instead of the Whisper
// server; the rest of the dictation path doesn't change.
//
// internal/mac/speech starts the helper, restarts it if it dies, and reports
// its status: which engine is running, and whether speech stays on this Mac
// or goes to Apple's servers (users must be told that plainly).
package main

import (
	"log"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"

	"github.com/TeeJS/lucidtype/internal/mac/speech"
)

var (
	speechMu   sync.Mutex
	appleSrv   *speech.Server // nil while Apple speech isn't running
	appleLang  string         // the language the running helper was started with
	appleState speech.Status  // latest status (also for Settings when it opens)

	// Settings (when open) listens for status changes here.
	speechListener func(speech.Status)
)

// appleSpeechAvailable: macOS 26 or newer, and the helper is in the bundle.
func appleSpeechAvailable() bool { return speech.Available("") }

func usesAppleSpeech(cfg Config) bool { return cfg.SpeechEngine == speechEngineApple }

// Speech on this PC is Windows only; the Mac has Apple speech instead.
func localSpeechChosen() bool         { return false }
func localSpeechNotSetUpText() string { return "" }

// transcribeSpeech: the server, or the Apple-speech helper (same protocol).
func transcribeSpeech(cfg Config, pcm []byte) (string, error) {
	return Transcribe(speechEndpoint(cfg), cfg.Language, pcm)
}

// platformFirstRunDefaults: a new Mac with no Whisper server set gets Apple
// speech when it can, so dictation works out of the box.
func platformFirstRunDefaults(cfg *Config) {
	if cfg.WhisperHost == "" && appleSpeechAvailable() {
		cfg.SpeechEngine = speechEngineApple
		log.Print("config: first run on macOS 26+ with no Whisper server; using Apple speech")
	}
}

// helperLanguage turns config's language ("en", "de", "en-US") into what the
// helper wants. Apple needs a full locale ("en-US"), so a bare "en" means
// "the Mac's own language" (""), which is what nearly everyone wants.
func helperLanguage(lang string) string {
	if strings.ContainsAny(lang, "-_") {
		return lang
	}
	return ""
}

func startSpeechEngine(cfg Config) {
	if usesAppleSpeech(cfg) {
		startAppleSpeech(cfg.Language)
	}
}

func stopSpeechEngine() {
	speechMu.Lock()
	srv := appleSrv
	appleSrv = nil
	speechMu.Unlock()
	if srv != nil {
		srv.Stop()
		log.Print("speech: Apple speech helper stopped")
	}
}

// speechEngineChanged follows a Settings save: start, stop, or restart the
// helper (a new language needs a restart).
func speechEngineChanged(old, next Config) {
	switch {
	case !usesAppleSpeech(next):
		stopSpeechEngine()
	case !usesAppleSpeech(old) || helperLanguage(old.Language) != helperLanguage(next.Language):
		stopSpeechEngine()
		startAppleSpeech(next.Language)
	}
}

func startAppleSpeech(language string) {
	if !appleSpeechAvailable() {
		log.Print("speech: Apple speech chosen but not available (needs macOS 26 and the bundled helper)")
		return
	}
	speechMu.Lock()
	defer speechMu.Unlock()
	if appleSrv != nil {
		return
	}
	appleLang = helperLanguage(language)
	srv := speech.New(speech.Options{
		Language: appleLang,
		OnStatus: onAppleSpeechStatus,
		Log:      func(line string) { log.Printf("speech helper: %s", line) },
	})
	if err := srv.Start(); err != nil {
		log.Printf("speech: Apple speech helper didn't start: %v", err)
		return
	}
	appleSrv = srv
	log.Printf("speech: starting Apple speech helper (language %q)", orDefault(appleLang, "the Mac's"))
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// onAppleSpeechStatus logs real changes, tells the user once when speech
// starts going to Apple's servers, and updates Settings if it's open.
func onAppleSpeechStatus(st speech.Status) {
	speechMu.Lock()
	prev := appleState
	appleState = st
	listener := speechListener
	speechMu.Unlock()

	if st.Ready != prev.Ready || st.Engine != prev.Engine || st.OnDevice != prev.OnDevice ||
		st.AppleServers != prev.AppleServers || st.Error != prev.Error {
		log.Printf("speech: ready=%v engine=%s onDevice=%v appleServers=%v port=%d error=%q",
			st.Ready, st.Engine, st.OnDevice, st.AppleServers, st.Port, st.Error)
	}
	if st.AppleServers && !prev.AppleServers {
		go showTrayNotice("Speech is going to Apple's servers", appleServersWarning, false)
	}
	if listener != nil {
		fyne.Do(func() { listener(st) })
	}
}

// appleServersWarning is the plain explanation, used in the notice and in
// Settings.
const appleServersWarning = "Your dictation is being sent to Apple's servers, not kept on this Mac. " +
	"To keep it on this Mac, turn on Dictation in System Settings → Keyboard."

// speechConfigured: with Apple speech chosen, dictation can run whenever the
// helper can; otherwise the Whisper server must be filled in.
func speechConfigured(cfg Config) bool {
	if usesAppleSpeech(cfg) {
		return appleSpeechAvailable()
	}
	return cfg.EndpointConfigured()
}

// speechEndpoint is where to send audio. For Apple speech that's the helper;
// right after launch it may still be starting, so wait for it a little
// (it's normally ready in about a second).
func speechEndpoint(cfg Config) string {
	if !usesAppleSpeech(cfg) {
		return cfg.Endpoint()
	}
	speechMu.Lock()
	srv := appleSrv
	speechMu.Unlock()
	if srv == nil {
		startAppleSpeech(cfg.Language)
		speechMu.Lock()
		srv = appleSrv
		speechMu.Unlock()
		if srv == nil {
			return cfg.Endpoint() // couldn't start; the transcribe error says why
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for !srv.Status().Ready && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if !srv.Status().Ready {
		log.Printf("speech: Apple speech helper not ready after 10s (%s)", srv.Status().Error)
	}
	return srv.Addr()
}
