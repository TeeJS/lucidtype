//go:build windows

package main

// Live checks of speech-to-text on this PC, through LucidType's real code:
// download, check and unpack a model, load the engine on demand, transcribe
// 48 kHz audio (what the recorder produces), unload, and confirm the DLLs
// are gone from the process. Opt-in, because it downloads 108 MB and needs
// the engine DLLs:
//
//	$env:LUCIDTYPE_LIVE_SPEECH = '1'
//	$env:LUCIDTYPE_SPEECH_ENGINE_DIR = '<folder with sherpa-onnx-c-api.dll and onnxruntime.dll>'
//	$env:LUCIDTYPE_SPEECH_MODELS_URL = '<base URL holding the archives>'   # optional; default is our release
//	$env:LUCIDTYPE_SPEECH_V3_DIR = '<folder holding an unpacked Parakeet v3>' # optional extra check
//	go test -run TestLocalSpeechLive -v -count=1 .

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func dllLoaded(name string) bool {
	p, _ := windows.UTF16PtrFromString(name)
	var h windows.Handle
	err := windows.GetModuleHandleEx(windows.GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT, p, &h)
	return err == nil && h != 0
}

// speech48k reads a 16 kHz 16-bit mono WAV and repeats each sample 3 times:
// crude, but it is the 48 kHz shape the recorder hands to the engine.
func speech48k(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 12; i+8 <= len(b); {
		id, sz := string(b[i:i+4]), int(binary.LittleEndian.Uint32(b[i+4:i+8]))
		if id == "data" {
			d := b[i+8 : min(i+8+sz, len(b))]
			out := make([]byte, 0, len(d)*3)
			for k := 0; k+1 < len(d); k += 2 {
				for r := 0; r < 3; r++ {
					out = append(out, d[k], d[k+1])
				}
			}
			return out
		}
		i += 8 + sz
	}
	t.Fatal("no data chunk in " + path)
	return nil
}

func waitReady(t *testing.T, id string) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		st := currentLocalSpeechStatus()
		if st.State == localSpeechReady && st.ModelID == id {
			return
		}
		if st.State == localSpeechFailed {
			t.Fatalf("load failed: %s", st.Err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("model didn't load in 90 s")
}

func TestLocalSpeechLive(t *testing.T) {
	if os.Getenv("LUCIDTYPE_LIVE_SPEECH") != "1" {
		t.Skip("set LUCIDTYPE_LIVE_SPEECH=1 (see the file's comment)")
	}
	speechEngineFolderOverride = os.Getenv("LUCIDTYPE_SPEECH_ENGINE_DIR")
	speechModelsRootOverride = t.TempDir()
	t.Cleanup(func() { speechEngineFolderOverride, speechModelsRootOverride = "", "" })
	if m := speechEngineMissing(); len(m) > 0 {
		t.Fatalf("engine files missing: %v", m)
	}
	if dllLoaded(speechEngineDLL) || dllLoaded(speechEngineRuntime) {
		t.Fatal("engine loaded before anything asked for it")
	}

	// 1. Download the light model through the real downloader.
	light := speechModelByID("parakeet-110m-en")
	start := time.Now()
	if err := installSpeechModel(t.Context(), speechModelsRoot(), speechModelsURL(), light, nil); err != nil {
		t.Fatalf("download: %v", err)
	}
	t.Logf("downloaded and checked %s in %.1fs", light.ID, time.Since(start).Seconds())

	// 2. Load it and transcribe 48 kHz audio.
	requestLocalSpeech(light.ID)
	waitReady(t, light.ID)
	if !dllLoaded(speechEngineDLL) || !dllLoaded(speechEngineRuntime) {
		t.Fatal("engine not loaded after the request")
	}
	wav := os.Getenv("LUCIDTYPE_SPEECH_TEST_WAV")
	if wav == "" {
		t.Skip("set LUCIDTYPE_SPEECH_TEST_WAV to a 16 kHz mono WAV of English speech")
	}
	pcm := speech48k(t, wav)
	start = time.Now()
	text, err := localTranscribe(light.ID, pcm)
	if err != nil {
		t.Fatal(err)
	}
	audio := float64(len(pcm)) / 2 / 48000
	t.Logf("%s: %.1fs of 48 kHz audio in %.2fs: %q", light.ID, audio, time.Since(start).Seconds(), text)
	if want := os.Getenv("LUCIDTYPE_SPEECH_TEST_WANT"); want != "" && !strings.Contains(strings.ToLower(text), strings.ToLower(want)) {
		t.Fatalf("transcript doesn't contain %q", want)
	}

	// 3. Parakeet v3 from an existing unpacked copy, if given: switching
	// models keeps the engine and swaps the model.
	if v3dir := os.Getenv("LUCIDTYPE_SPEECH_V3_DIR"); v3dir != "" {
		speechModelsRootOverride = filepath.Dir(v3dir)
		v3 := speechModelByID("parakeet-v3")
		requestLocalSpeech(v3.ID)
		waitReady(t, v3.ID)
		start = time.Now()
		text, err := localTranscribe(v3.ID, pcm)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %.1fs of 48 kHz audio in %.2fs: %q", v3.ID, audio, time.Since(start).Seconds(), text)
	}

	// 4. Switch off: the DLLs must leave the process.
	requestLocalSpeech("")
	deadline := time.Now().Add(10 * time.Second)
	for currentLocalSpeechStatus().State != localSpeechOff && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if dllLoaded(speechEngineDLL) || dllLoaded(speechEngineRuntime) {
		t.Fatal("engine still loaded after switching off")
	}
	if _, crashed := localSpeechCrashedLastRun(); crashed {
		t.Fatal("the in-use marker was left behind")
	}
}
