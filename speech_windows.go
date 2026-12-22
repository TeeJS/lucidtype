//go:build windows

// speech_windows.go: Windows' speech engines. Speech goes to the Wyoming
// server in Settings (as it always did), or, with "On this PC" chosen
// (SpeechEngine "local"), to the engine inside LucidType
// (speech_local_windows.go). The Mac fills the same seam with Apple speech
// (speech_darwin.go).
package main

import (
	"context"
	"fmt"
	"log"
	"sync"

	"fyne.io/fyne/v2"
)

func usesLocalSpeech(cfg Config) bool { return cfg.SpeechEngine == speechEngineLocal }

// localSpeechChosen: for the "couldn't transcribe" texts (failures.go).
// (No config yet, as in tests: the server texts.)
func localSpeechChosen() bool {
	c := appConfig.Load()
	return c != nil && usesLocalSpeech(*c)
}

func platformFirstRunDefaults(*Config) {}

// startSpeechEngine: at start-up, load the model in the background so the
// first dictation doesn't wait for it. First, if the engine crashed
// LucidType last time, switch "On this PC" off and say so.
func startSpeechEngine(cfg Config) {
	if checkLocalSpeechCrash(cfg) {
		return
	}
	if usesLocalSpeech(cfg) && speechModelInstalled(speechModelsRoot(), speechModelByID(cfg.SpeechModel)) {
		requestLocalSpeech(speechModelByID(cfg.SpeechModel).ID)
	}
}

func stopSpeechEngine() {
	cancelSpeechDownload()
}

// speechEngineChanged follows a Settings save: load, swap or unload.
func speechEngineChanged(old, next Config) {
	switch {
	case !usesLocalSpeech(next):
		if usesLocalSpeech(old) {
			requestLocalSpeech("")
		}
	case !usesLocalSpeech(old) || speechModelByID(old.SpeechModel).ID != speechModelByID(next.SpeechModel).ID:
		if speechModelInstalled(speechModelsRoot(), speechModelByID(next.SpeechModel)) {
			requestLocalSpeech(speechModelByID(next.SpeechModel).ID)
		}
	}
}

// speechConfigured: "On this PC" needs the engine files and a downloaded
// model (or one downloading, which dictation then waits for briefly);
// the server needs an address.
func speechConfigured(cfg Config) bool {
	if usesLocalSpeech(cfg) {
		return len(speechEngineMissing()) == 0 &&
			speechModelInstalled(speechModelsRoot(), speechModelByID(cfg.SpeechModel))
	}
	return cfg.EndpointConfigured()
}

func speechEndpoint(cfg Config) string { return cfg.Endpoint() }

// transcribeSpeech turns one recorded piece into text with the chosen engine.
func transcribeSpeech(cfg Config, pcm []byte) (string, error) {
	if usesLocalSpeech(cfg) {
		return localTranscribe(speechModelByID(cfg.SpeechModel).ID, pcm)
	}
	return Transcribe(speechEndpoint(cfg), cfg.Language, pcm)
}

// checkLocalSpeechCrash: the engine was working when LucidType last ended,
// so it took LucidType down. Turn "On this PC" off so it can't happen again
// on the next dictation, and tell the user, with Settings on Dictation.
func checkLocalSpeechCrash(cfg Config) bool {
	what, crashed := localSpeechCrashedLastRun()
	if !crashed {
		return false
	}
	log.Printf("speech on this PC: LucidType closed while the speech engine was %s", what)
	if !usesLocalSpeech(cfg) {
		return false
	}
	configWriteMu.Lock()
	next := currentConfig()
	next.SpeechEngine = ""
	err := next.Save()
	if err == nil {
		appConfig.Store(&next)
	}
	configWriteMu.Unlock()
	if err != nil {
		log.Printf("speech on this PC: couldn't switch it off after the crash: %v", err)
	}
	go noticeThenSettings("Speech on this PC was switched off",
		"LucidType closed unexpectedly while the speech engine was working, so it has switched speech-to-text on this PC off. "+
			"Opening Settings so you can turn it back on, try the other model, or use a speech server.", true, "Dictation")
	return true
}

// localSpeechNotSetUpText says why "On this PC" can't transcribe yet.
func localSpeechNotSetUpText() string {
	switch {
	case len(speechEngineMissing()) > 0:
		return "The speech engine files are missing from LucidType's folder, so nothing was typed. Settings opens when you stop, so you can get them."
	case currentSpeechDownload().Running:
		return "The speech model is still downloading, so nothing was typed. Settings opens when you stop, so you can see how far it is."
	default:
		return "The speech model isn't downloaded yet, so nothing was typed. Settings opens when you stop, so you can download it."
	}
}

// ---- model downloads ----
//
// One download at a time, owned here rather than by the Settings window, so
// it keeps going when Settings (or the setup window) is closed.

type speechDownloadStatus struct {
	ModelID     string // "" = no download running and none failed
	Running     bool
	Done, Total int64
	Err         string // the last download's error, if it failed
}

var (
	dlMu       sync.Mutex
	dlStatus   speechDownloadStatus
	dlCancel   context.CancelFunc
	dlListener func(speechDownloadStatus)
	// dlTellWhenDone: a notice when the download ends (set when it was
	// started from setup, where nobody is watching a progress bar).
	dlTellWhenDone bool
)

func currentSpeechDownload() speechDownloadStatus {
	dlMu.Lock()
	defer dlMu.Unlock()
	return dlStatus
}

func setSpeechDownload(st speechDownloadStatus) {
	dlMu.Lock()
	dlStatus = st
	l := dlListener
	dlMu.Unlock()
	if l != nil {
		fyne.Do(func() { l(st) })
	}
}

// startSpeechDownload downloads modelID unless a download is running.
// tell: show a notice when it ends.
func startSpeechDownload(modelID string, tell bool) {
	m := speechModelByID(modelID)
	dlMu.Lock()
	if dlStatus.Running {
		dlMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	dlCancel = cancel
	dlTellWhenDone = tell
	dlMu.Unlock()
	setSpeechDownload(speechDownloadStatus{ModelID: m.ID, Running: true, Total: m.Size})
	log.Printf("speech on this PC: downloading %s (%d bytes)", m.ID, m.Size)
	go func() {
		err := installSpeechModel(ctx, speechModelsRoot(), speechModelsURL(), m, func(done, total int64) {
			setSpeechDownload(speechDownloadStatus{ModelID: m.ID, Running: true, Done: done, Total: total})
		})
		dlMu.Lock()
		tellUser := dlTellWhenDone
		dlCancel = nil
		dlMu.Unlock()
		switch {
		case err == nil:
			log.Printf("speech on this PC: %s downloaded", m.ID)
			setSpeechDownload(speechDownloadStatus{ModelID: m.ID, Done: m.Size, Total: m.Size})
			// Already chosen and saved? Load it now.
			if cfg := currentConfig(); usesLocalSpeech(cfg) && speechModelByID(cfg.SpeechModel).ID == m.ID {
				requestLocalSpeech(m.ID)
			}
			if tellUser {
				showTrayNotice("Speech model downloaded", "Dictation now works on this PC, with no server.", false)
			}
		case ctx.Err() != nil:
			log.Printf("speech on this PC: download of %s cancelled", m.ID)
			setSpeechDownload(speechDownloadStatus{})
		default:
			log.Printf("speech on this PC: download of %s failed: %v", m.ID, err)
			setSpeechDownload(speechDownloadStatus{ModelID: m.ID, Err: err.Error()})
			if tellUser {
				noticeThenSettings("The speech model didn't download",
					fmt.Sprintf("%v. Opening Settings so you can try again.", err), true, "Dictation")
			}
		}
	}()
}

func cancelSpeechDownload() {
	dlMu.Lock()
	c := dlCancel
	dlMu.Unlock()
	if c != nil {
		c()
	}
}
