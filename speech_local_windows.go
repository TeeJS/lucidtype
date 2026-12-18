//go:build windows

// speech_local_windows.go: speech-to-text on this PC (Windows), inside
// LucidType's own process. Charter: docs/local-speech-charter.md.
//
// # Why the engine is loaded by hand
//
// The speech engine is sherpa-onnx: two DLLs that ship next to
// lucidtype.exe (sherpa-onnx-c-api.dll, which pulls in onnxruntime.dll,
// about 22 MB together). The usual way to use a DLL from Go is to LINK it,
// and Windows then loads it the moment the program starts, used or not,
// and refuses to start the program at all if the file is missing. T.J.'s
// rule for this feature: with the setting off, LucidType must not use any
// more memory than before. So we don't link it. The C code below asks
// Windows to load the DLL only when "On this PC" is on (LoadLibraryExW),
// looks up the handful of functions we call (GetProcAddress), and gives
// the DLL back (FreeLibrary) when the setting is turned off. Measured
// 2026-12-18: 12 MB before, about 840 MB with Parakeet v3 loaded and
// transcribing, 19 MB after turning it off again.
//
// The C structs come from third_party/sherpa-onnx/c-api.h, which must be
// the same sherpa-onnx version as the DLLs (see its README).
//
// # Safety
//
//   - Release builds carry the SHA-256 of both DLLs (set by the release
//     workflow with -X), and the files are checked before every load, so a
//     swapped DLL is never loaded. Dev builds log that they skip the check.
//   - A crash inside the engine takes LucidType down with it. A marker file
//     is written while the engine is working; if LucidType finds it at the
//     next start, the engine crashed it, so "On this PC" is switched off and
//     the user is told, with Settings opened on the Dictation tab
//     (checkLocalSpeechCrash).
//   - All calls into the engine are serialized (callMu): loading, unloading
//     and transcribing never overlap.
package main

/*
#cgo CFLAGS: -I${SRCDIR}/third_party/sherpa-onnx
#include <windows.h>
#include <stdlib.h>
#include <string.h>
#include "c-api.h"

typedef const SherpaOnnxOfflineRecognizer *(*lt_fnCreateRec)(const SherpaOnnxOfflineRecognizerConfig *);
typedef void (*lt_fnDestroyRec)(const SherpaOnnxOfflineRecognizer *);
typedef const SherpaOnnxOfflineStream *(*lt_fnCreateStream)(const SherpaOnnxOfflineRecognizer *);
typedef void (*lt_fnDestroyStream)(const SherpaOnnxOfflineStream *);
typedef void (*lt_fnAccept)(const SherpaOnnxOfflineStream *, int32_t, const float *, int32_t);
typedef void (*lt_fnDecode)(const SherpaOnnxOfflineRecognizer *, const SherpaOnnxOfflineStream *);
typedef const SherpaOnnxOfflineRecognizerResult *(*lt_fnGetResult)(const SherpaOnnxOfflineStream *);
typedef void (*lt_fnDestroyResult)(const SherpaOnnxOfflineRecognizerResult *);

static HMODULE lt_lib;
static lt_fnCreateRec lt_createRec;
static lt_fnDestroyRec lt_destroyRec;
static lt_fnCreateStream lt_createStream;
static lt_fnDestroyStream lt_destroyStream;
static lt_fnAccept lt_accept;
static lt_fnDecode lt_decode;
static lt_fnGetResult lt_getResult;
static lt_fnDestroyResult lt_destroyResult;
static const SherpaOnnxOfflineRecognizer *lt_rec;

// lt_load loads sherpa-onnx-c-api.dll from its full path. The flags make
// Windows look for its own dependency (onnxruntime.dll) in that same
// folder, then in System32, and nowhere else: not PATH, not the current
// folder. Returns 0, a Windows error code, or -1 if a function is missing
// (a DLL of a different version).
static int lt_load(const wchar_t *path) {
	if (lt_lib) return 0;
	lt_lib = LoadLibraryExW(path, NULL, LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR | LOAD_LIBRARY_SEARCH_SYSTEM32);
	if (!lt_lib) return (int)GetLastError();
	lt_createRec = (lt_fnCreateRec)GetProcAddress(lt_lib, "SherpaOnnxCreateOfflineRecognizer");
	lt_destroyRec = (lt_fnDestroyRec)GetProcAddress(lt_lib, "SherpaOnnxDestroyOfflineRecognizer");
	lt_createStream = (lt_fnCreateStream)GetProcAddress(lt_lib, "SherpaOnnxCreateOfflineStream");
	lt_destroyStream = (lt_fnDestroyStream)GetProcAddress(lt_lib, "SherpaOnnxDestroyOfflineStream");
	lt_accept = (lt_fnAccept)GetProcAddress(lt_lib, "SherpaOnnxAcceptWaveformOffline");
	lt_decode = (lt_fnDecode)GetProcAddress(lt_lib, "SherpaOnnxDecodeOfflineStream");
	lt_getResult = (lt_fnGetResult)GetProcAddress(lt_lib, "SherpaOnnxGetOfflineStreamResult");
	lt_destroyResult = (lt_fnDestroyResult)GetProcAddress(lt_lib, "SherpaOnnxDestroyOfflineRecognizerResult");
	if (!lt_createRec || !lt_destroyRec || !lt_createStream || !lt_destroyStream ||
	    !lt_accept || !lt_decode || !lt_getResult || !lt_destroyResult) {
		FreeLibrary(lt_lib);
		lt_lib = NULL;
		return -1;
	}
	return 0;
}

// lt_create makes the recognizer for a NeMo Parakeet (transducer) model.
// Returns 1 on success. sherpa-onnx returns NULL, rather than crashing,
// for a model it can't load.
static int lt_create(const char *enc, const char *dec, const char *join, const char *tokens, int threads) {
	if (lt_rec) { lt_destroyRec(lt_rec); lt_rec = NULL; }
	SherpaOnnxOfflineRecognizerConfig c;
	memset(&c, 0, sizeof c);
	c.feat_config.sample_rate = 16000;
	c.feat_config.feature_dim = 80;
	c.model_config.transducer.encoder = enc;
	c.model_config.transducer.decoder = dec;
	c.model_config.transducer.joiner = join;
	c.model_config.tokens = tokens;
	c.model_config.num_threads = threads;
	c.model_config.provider = "cpu";
	c.model_config.model_type = "nemo_transducer";
	c.decoding_method = "greedy_search";
	lt_rec = lt_createRec(&c);
	return lt_rec != NULL;
}

// lt_transcribe runs one piece of audio. The engine resamples to 16 kHz
// itself, so the recorder's 48 kHz goes in as it is. The returned text
// must be freed with free().
static char *lt_transcribe(const float *samples, int n, int rate) {
	const SherpaOnnxOfflineStream *st = lt_createStream(lt_rec);
	lt_accept(st, rate, samples, n);
	lt_decode(lt_rec, st);
	const SherpaOnnxOfflineRecognizerResult *r = lt_getResult(st);
	char *out = _strdup(r && r->text ? r->text : "");
	if (r) lt_destroyResult(r);
	lt_destroyStream(st);
	return out;
}

// lt_unload frees the model and gives both DLLs back to Windows.
static void lt_unload(void) {
	if (lt_rec) { lt_destroyRec(lt_rec); lt_rec = NULL; }
	if (lt_lib) { FreeLibrary(lt_lib); lt_lib = NULL; }
}
*/
import "C"

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"fyne.io/fyne/v2"
	"golang.org/x/sys/windows"
)

// The engine's files, next to lucidtype.exe.
const (
	speechEngineDLL     = "sherpa-onnx-c-api.dll"
	speechEngineRuntime = "onnxruntime.dll"
)

// SHA-256 of the two DLLs this build shipped with. The release workflow
// sets them (-X main.speechEngineSHA256=... and ...RuntimeSHA256), after
// signing the DLLs. Empty in a dev build: the check is skipped and logged.
var (
	speechEngineSHA256        string
	speechEngineRuntimeSHA256 string
)

// localSpeechState is what Settings shows for the engine.
type localSpeechState int

const (
	localSpeechOff     localSpeechState = iota // not loaded (setting off, or not set up)
	localSpeechLoading                         // loading the model (a few seconds)
	localSpeechReady                           // loaded, transcribing on request
	localSpeechFailed                          // couldn't load; Err says why
)

type localSpeechStatus struct {
	State   localSpeechState
	ModelID string
	Err     string
}

var (
	// callMu serializes every call into the engine.
	callMu sync.Mutex

	lsMu       sync.Mutex
	lsStatus   localSpeechStatus
	lsLoaded   string // the model in memory ("" = none)
	lsWant     string // the model the latest request asked for ("" = unload)
	lsListener func(localSpeechStatus)
)

// Seams for the live test (speech_local_live_windows_test.go): the test
// binary isn't next to the DLLs, and mustn't use the real models folder.
var (
	speechEngineFolderOverride string
	speechModelsRootOverride   string
)

// speechEngineFolder is where the DLLs ship: lucidtype.exe's folder.
func speechEngineFolder() string {
	if speechEngineFolderOverride != "" {
		return speechEngineFolderOverride
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Dir(exe)
}

// speechEngineMissing lists the engine files that aren't next to the exe
// (e.g. someone copied only lucidtype.exe out of the portable zip).
func speechEngineMissing() []string {
	dir := speechEngineFolder()
	var missing []string
	for _, f := range []string{speechEngineDLL, speechEngineRuntime} {
		if fi, err := os.Stat(filepath.Join(dir, f)); err != nil || fi.IsDir() {
			missing = append(missing, f)
		}
	}
	return missing
}

// speechModelsRoot is where downloaded models live:
// %LOCALAPPDATA%\lucidtype\speech-models (data, never programs).
func speechModelsRoot() string {
	if speechModelsRootOverride != "" {
		return speechModelsRootOverride
	}
	d := dataDir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, "speech-models")
}

// speechThreads: half the logical processors, 1..8. Measured 2026-12-18 on
// a 12-thread CPU: 6 threads ran Parakeet v3 at about 7x real time, all 12
// at about 3x (the second thread of each core only gets in the way).
func speechThreads() int {
	n := runtime.NumCPU() / 2
	if n < 1 {
		n = 1
	}
	if n > 8 {
		n = 8
	}
	return n
}

func setLocalSpeechStatus(st localSpeechStatus) {
	lsMu.Lock()
	lsStatus = st
	l := lsListener
	lsMu.Unlock()
	if l != nil {
		fyne.Do(func() { l(st) })
	}
}

func currentLocalSpeechStatus() localSpeechStatus {
	lsMu.Lock()
	defer lsMu.Unlock()
	return lsStatus
}

// requestLocalSpeech loads modelID in the background ("" unloads). Later
// requests win: a load that finishes after the user switched off is
// unloaded again.
func requestLocalSpeech(modelID string) {
	lsMu.Lock()
	lsWant = modelID
	lsMu.Unlock()
	if modelID != "" {
		setLocalSpeechStatus(localSpeechStatus{State: localSpeechLoading, ModelID: modelID})
	}
	go syncLocalSpeech()
}

// syncLocalSpeech brings the engine in line with lsWant.
func syncLocalSpeech() {
	callMu.Lock()
	defer callMu.Unlock()
	lsMu.Lock()
	want, loaded := lsWant, lsLoaded
	lsMu.Unlock()
	if want == loaded {
		if want != "" {
			setLocalSpeechStatus(localSpeechStatus{State: localSpeechReady, ModelID: want})
		}
		return
	}
	if want == "" {
		C.lt_unload()
		lsMu.Lock()
		lsLoaded = ""
		lsMu.Unlock()
		setLocalSpeechStatus(localSpeechStatus{State: localSpeechOff})
		log.Print("speech on this PC: engine unloaded")
		return
	}
	start := time.Now()
	err := loadLocalSpeechLocked(want)
	lsMu.Lock()
	if err != nil {
		lsLoaded = ""
	} else {
		lsLoaded = want
	}
	lsMu.Unlock()
	if err != nil {
		log.Printf("speech on this PC: couldn't load %s: %v", want, err)
		setLocalSpeechStatus(localSpeechStatus{State: localSpeechFailed, ModelID: want, Err: err.Error()})
		return
	}
	log.Printf("speech on this PC: %s loaded in %.1fs (%d threads)", want, time.Since(start).Seconds(), speechThreads())
	setLocalSpeechStatus(localSpeechStatus{State: localSpeechReady, ModelID: want})
	// The user may have switched off (or picked another model) meanwhile.
	lsMu.Lock()
	again := lsWant != lsLoaded
	lsMu.Unlock()
	if again {
		go syncLocalSpeech()
	}
}

// loadLocalSpeechLocked loads the DLLs (checking them first) and the model.
// Caller holds callMu.
func loadLocalSpeechLocked(modelID string) error {
	if missing := speechEngineMissing(); len(missing) > 0 {
		return fmt.Errorf("the speech engine files aren't next to lucidtype.exe (%s)", strings.Join(missing, ", "))
	}
	m := speechModelByID(modelID)
	root := speechModelsRoot()
	if !speechModelInstalled(root, m) {
		return errors.New("the speech model isn't downloaded yet")
	}
	dir := speechEngineFolder()
	if err := checkSpeechEngineFiles(dir); err != nil {
		C.lt_unload()
		return err
	}
	markEngineInUse("loading " + modelID)
	defer clearEngineInUse()
	p, err := windows.UTF16PtrFromString(filepath.Join(dir, speechEngineDLL))
	if err != nil {
		return err
	}
	if rc := C.lt_load((*C.wchar_t)(unsafe.Pointer(p))); rc != 0 {
		if rc == -1 {
			return errors.New("the speech engine files are from a different version")
		}
		return fmt.Errorf("Windows couldn't load the speech engine (error %d)", int(rc))
	}
	cs := func(s string) *C.char { return C.CString(s) }
	md := filepath.Join(root, m.Dir)
	args := []*C.char{cs(filepath.Join(md, "encoder.int8.onnx")), cs(filepath.Join(md, "decoder.int8.onnx")),
		cs(filepath.Join(md, "joiner.int8.onnx")), cs(filepath.Join(md, "tokens.txt"))}
	defer func() {
		for _, a := range args {
			C.free(unsafe.Pointer(a))
		}
	}()
	if C.lt_create(args[0], args[1], args[2], args[3], C.int(speechThreads())) == 0 {
		C.lt_unload()
		return errors.New("the speech model couldn't be loaded; it may be damaged (Delete it and download it again)")
	}
	return nil
}

// checkSpeechEngineFiles compares the DLLs with the hashes this build
// shipped with. Dev builds have none and skip it (logged once).
func checkSpeechEngineFiles(dir string) error {
	if speechEngineSHA256 == "" || speechEngineRuntimeSHA256 == "" {
		log.Print("speech on this PC: dev build, engine files not hash-checked")
		return nil
	}
	for f, want := range map[string]string{speechEngineDLL: speechEngineSHA256, speechEngineRuntime: speechEngineRuntimeSHA256} {
		got, err := fileSHA256(filepath.Join(dir, f))
		if err != nil {
			return err
		}
		if !strings.EqualFold(got, want) {
			return fmt.Errorf("%s isn't the file this LucidType shipped with, so it wasn't loaded. Reinstall LucidType", f)
		}
	}
	return nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// localTranscribe turns one piece of 48 kHz 16-bit mono audio into text.
// Right after start-up the model may still be loading; wait for it (it
// takes about 5 s for Parakeet v3).
func localTranscribe(modelID string, pcm []byte) (string, error) {
	deadline := time.Now().Add(60 * time.Second)
	asked := false
	for {
		st := currentLocalSpeechStatus()
		if st.State == localSpeechReady && st.ModelID == modelID {
			break
		}
		if st.State == localSpeechFailed && asked {
			return "", fmt.Errorf("speech on this PC isn't working: %s", st.Err)
		}
		// Not loaded, an earlier attempt failed, or another model: ask once
		// (e.g. the model finished downloading after start-up).
		if !asked && (st.State != localSpeechLoading || st.ModelID != modelID) {
			requestLocalSpeech(modelID)
			asked = true
		}
		if time.Now().After(deadline) {
			return "", errors.New("the speech model is still loading")
		}
		time.Sleep(50 * time.Millisecond)
	}
	samples := pcm16ToFloat(pcm)
	if len(samples) == 0 {
		return "", nil
	}
	callMu.Lock()
	defer callMu.Unlock()
	lsMu.Lock()
	loaded := lsLoaded
	lsMu.Unlock()
	if loaded != modelID {
		return "", errors.New("the speech model was switched off")
	}
	markEngineInUse("transcribing")
	defer clearEngineInUse()
	out := C.lt_transcribe((*C.float)(unsafe.Pointer(&samples[0])), C.int(len(samples)), C.int(captureSampleRate))
	defer C.free(unsafe.Pointer(out))
	return C.GoString(out), nil
}

// ---- crash marker ----

func engineMarkerPath() string {
	d := dataDir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, "speech-engine-in-use")
}

func markEngineInUse(what string) {
	if p := engineMarkerPath(); p != "" {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(what+" since "+time.Now().Format(time.RFC3339)), 0o644)
	}
}

func clearEngineInUse() {
	if p := engineMarkerPath(); p != "" {
		_ = os.Remove(p)
	}
}

// localSpeechCrashedLastRun reports (and clears) a marker left by a crash
// inside the engine during the previous run.
func localSpeechCrashedLastRun() (string, bool) {
	p := engineMarkerPath()
	if p == "" {
		return "", false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", false
	}
	_ = os.Remove(p)
	return string(b), true
}
