package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// failureSeams swaps the notice, the Settings opener and the clock for the
// test and puts them back afterwards.
func failureSeams(t *testing.T) (notices *[]string, tabs *[]string, clock *time.Time) {
	t.Helper()
	oldNotice, oldTab, oldNow := failureNoticeFn, failureOpenTabFn, failureNow
	var n, tb []string
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	failureNoticeFn = func(title, text string, isError bool) { n = append(n, title+" | "+text) }
	failureOpenTabFn = func(tab string) { tb = append(tb, tab) }
	failureNow = func() time.Time { return now }
	failureMu.Lock()
	failureLast = map[string]time.Time{}
	failureHolds, failureHeldTab = 0, ""
	failureMu.Unlock()
	t.Cleanup(func() {
		failureNoticeFn, failureOpenTabFn, failureNow = oldNotice, oldTab, oldNow
		configLoadProblem, brokenConfigCopy = "", ""
	})
	return &n, &tb, &now
}

func TestSpeechFailureIsToldOnceAMinuteAndOpensDictation(t *testing.T) {
	notices, tabs, clock := failureSeams(t)
	tellSpeechFailed()
	tellSpeechFailed() // the next chunk of the same recording
	if len(*notices) != 1 || len(*tabs) != 1 || (*tabs)[0] != "Dictation" {
		t.Fatalf("want one notice and Settings on Dictation, got %v / %v", *notices, *tabs)
	}
	if !strings.Contains((*notices)[0], "didn't answer") || !strings.Contains((*notices)[0], "Settings opens") {
		t.Fatalf("notice should say what happened and what is opening: %q", (*notices)[0])
	}
	*clock = clock.Add(failureQuiet + time.Second)
	tellSpeechFailed()
	if len(*notices) != 2 {
		t.Fatalf("after the quiet minute it is told again, got %d", len(*notices))
	}
}

func TestDifferentFailuresDoNotSilenceEachOther(t *testing.T) {
	notices, tabs, _ := failureSeams(t)
	tellSpeechNotSetUp()
	tellMicFailed(errors.New("device unplugged"))
	if len(*notices) != 2 || len(*tabs) != 2 {
		t.Fatalf("want two notices, got %v", *notices)
	}
	if !strings.Contains((*notices)[1], "device unplugged") {
		t.Fatalf("the mic notice should carry the reason: %q", (*notices)[1])
	}
}

func TestPasteFailureSaysWhereTheTextIs(t *testing.T) {
	if pasteFailuresToldByOS {
		t.Skip("this OS's paste code shows its own notices")
	}
	notices, tabs, clock := failureSeams(t)
	tellPasteFailed(true)
	if len(*notices) != 1 || !strings.Contains((*notices)[0], "is on the clipboard") || len(*tabs) != 0 {
		t.Fatalf("want a clipboard notice and no Settings window, got %v / %v", *notices, *tabs)
	}
	*clock = clock.Add(2 * failureQuiet)
	tellPasteFailed(false)
	if strings.Contains((*notices)[1], "is on the clipboard") {
		t.Fatalf("must not claim the text is on the clipboard when the copy failed: %q", (*notices)[1])
	}
}

func TestUnreadableConfigIsKeptAndTold(t *testing.T) {
	notices, tabs, _ := failureSeams(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	broken := []byte(`{"whisper_host": "10.0.0.5", oops`)
	tellConfigProblem()
	if len(*notices) != 0 {
		t.Fatal("a readable config must say nothing")
	}
	keepBrokenConfig(path, broken, errors.New("invalid character 'o'"))
	if brokenConfigCopy == "" {
		t.Fatal("no copy was kept")
	}
	got, err := os.ReadFile(brokenConfigCopy)
	if err != nil || string(got) != string(broken) {
		t.Fatalf("the kept copy must be the unreadable file, byte for byte: %v %q", err, got)
	}
	tellConfigProblem()
	if len(*notices) != 1 || !strings.Contains((*notices)[0], filepath.Base(brokenConfigCopy)) || len(*tabs) != 1 {
		t.Fatalf("want one notice naming the kept file and Settings opened, got %v / %v", *notices, *tabs)
	}
}

func TestSettingsWaitsUntilTheRecordingIsPasted(t *testing.T) {
	notices, tabs, _ := failureSeams(t)
	release := holdFailureSettings()
	tellSpeechFailed()
	if len(*notices) != 1 || len(*tabs) != 0 {
		t.Fatalf("while text is being pasted: the notice shows, Settings waits; got %v / %v", *notices, *tabs)
	}
	release()
	release() // a second call must not open it twice
	if len(*tabs) != 1 || (*tabs)[0] != "Dictation" {
		t.Fatalf("Settings opens once when the recording is done, got %v", *tabs)
	}
}

func TestMicNoticeOpensAudioAfterTheRecording(t *testing.T) {
	notices, tabs, _ := failureSeams(t)
	release := holdFailureSettings()
	noticeThenSettings("Microphone not found", "listening on another mic", false, "Audio")
	if len(*notices) != 1 || len(*tabs) != 0 {
		t.Fatalf("the notice shows at once and Settings waits, got %v / %v", *notices, *tabs)
	}
	release()
	if len(*tabs) != 1 || (*tabs)[0] != "Audio" {
		t.Fatalf("want Settings on Audio after the recording, got %v", *tabs)
	}
	noticeThenSettings("Too quiet to hear speech", "x", false, "Audio")
	if len(*tabs) != 2 {
		t.Fatalf("with no recording running it opens straight away, got %v", *tabs)
	}
}
