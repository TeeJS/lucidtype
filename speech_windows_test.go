//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withConfig makes cfg the live config for the test.
func withConfig(t *testing.T, cfg Config) {
	t.Helper()
	old := appConfig.Load()
	appConfig.Store(&cfg)
	t.Cleanup(func() { appConfig.Store(old) })
}

func TestSpeechTextsFollowTheChosenEngine(t *testing.T) {
	notices, tabs, _ := failureSeams(t)
	cfg := DefaultConfig()
	cfg.SpeechEngine = speechEngineLocal
	withConfig(t, cfg)
	speechEngineFolderOverride = t.TempDir() // no DLLs there
	t.Cleanup(func() { speechEngineFolderOverride = "" })

	tellSpeechNotSetUp()
	tellSpeechFailed()
	if len(*notices) != 2 || len(*tabs) != 2 || (*tabs)[0] != "Dictation" {
		t.Fatalf("want two notices opening Dictation, got %v / %v", *notices, *tabs)
	}
	if !strings.Contains((*notices)[0], "speech engine files are missing") {
		t.Fatalf("not-set-up text should name the missing engine files: %q", (*notices)[0])
	}
	if !strings.Contains((*notices)[1], "on this PC") || strings.Contains((*notices)[1], "server") {
		t.Fatalf("failed text should be about this PC, not a server: %q", (*notices)[1])
	}
	if !strings.Contains(pillNoServerText(), "on this PC") || !strings.Contains(pillSpeechFailedText(), "on this PC") {
		t.Fatal("recording bar texts should be about this PC")
	}

	cfg.SpeechEngine = ""
	withConfig(t, cfg)
	if !strings.Contains(pillNoServerText(), "speech server") {
		t.Fatal("with the server chosen the bar should talk about the server")
	}
}

func TestLocalSpeechNotConfiguredWithoutEngineOrModel(t *testing.T) {
	dir := t.TempDir()
	speechEngineFolderOverride = dir
	speechModelsRootOverride = t.TempDir()
	t.Cleanup(func() { speechEngineFolderOverride, speechModelsRootOverride = "", "" })
	cfg := DefaultConfig()
	cfg.SpeechEngine = speechEngineLocal
	if speechConfigured(cfg) {
		t.Fatal("configured with no engine files")
	}
	for _, f := range []string{speechEngineDLL, speechEngineRuntime} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if speechConfigured(cfg) {
		t.Fatal("configured with no model downloaded")
	}
	m := speechModelByID(cfg.SpeechModel)
	md := filepath.Join(speechModelsRootOverride, m.Dir)
	os.MkdirAll(md, 0o755)
	for _, f := range m.Files {
		os.WriteFile(filepath.Join(md, f), []byte("x"), 0o644)
	}
	if !speechConfigured(cfg) {
		t.Fatal("engine files and model present, but not configured")
	}
}

func TestCrashMarkerIsReportedOnce(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	markEngineInUse("transcribing")
	if what, crashed := localSpeechCrashedLastRun(); !crashed || !strings.HasPrefix(what, "transcribing") {
		t.Fatalf("marker not found: %q %v", what, crashed)
	}
	if _, crashed := localSpeechCrashedLastRun(); crashed {
		t.Fatal("the marker must be cleared once reported")
	}
	markEngineInUse("loading")
	clearEngineInUse()
	if _, crashed := localSpeechCrashedLastRun(); crashed {
		t.Fatal("a cleared marker is not a crash")
	}
}

func TestEngineHashCheck(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, speechEngineDLL), []byte("a"), 0o644)
	os.WriteFile(filepath.Join(dir, speechEngineRuntime), []byte("b"), 0o644)
	oldA, oldB := speechEngineSHA256, speechEngineRuntimeSHA256
	t.Cleanup(func() { speechEngineSHA256, speechEngineRuntimeSHA256 = oldA, oldB })
	speechEngineSHA256, speechEngineRuntimeSHA256 = "", ""
	if err := checkSpeechEngineFiles(dir); err != nil {
		t.Fatalf("dev build must skip the check: %v", err)
	}
	a, _ := fileSHA256(filepath.Join(dir, speechEngineDLL))
	b, _ := fileSHA256(filepath.Join(dir, speechEngineRuntime))
	speechEngineSHA256, speechEngineRuntimeSHA256 = a, strings.ToUpper(b)
	if err := checkSpeechEngineFiles(dir); err != nil {
		t.Fatalf("matching files refused: %v", err)
	}
	os.WriteFile(filepath.Join(dir, speechEngineRuntime), []byte("swapped"), 0o644)
	if err := checkSpeechEngineFiles(dir); err == nil {
		t.Fatal("a swapped DLL must be refused")
	}
}
