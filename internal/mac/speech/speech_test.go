//go:build darwin

package speech

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"testing"
	"time"
)

// --- pure pieces -----------------------------------------------------------

func TestApplyLineReady(t *testing.T) {
	st := Status{Host: "127.0.0.1"}
	line := `{"engine":"speechanalyzer","event":"ready","host":"127.0.0.1","language":"en-US","onDevice":true,"speechAuth":"notDetermined","sttPort":10311,"ttsPort":0,"voices":[{"name":"Samantha"}]}`
	if !applyLine(&st, []byte(line)) {
		t.Fatal("ready line not recognized")
	}
	if st.Port != 10311 || st.Engine != EngineSpeechAnalyzer || !st.OnDevice || st.Language != "en-US" || st.SpeechAuth != "notDetermined" {
		t.Fatalf("bad status from ready: %+v", st)
	}
	if st.Ready {
		t.Fatal("applyLine must not set Ready (the port is probed first)")
	}
}

func TestApplyLineDictationOff(t *testing.T) {
	st := Status{OnDevice: true}
	line := `{"code":"dictation-off","event":"stt-error","message":"On-device recognition needs Dictation. Using Apple's servers until then."}`
	if applyLine(&st, []byte(line)) {
		t.Fatal("stt-error reported as ready")
	}
	if !st.AppleServers || st.OnDevice || st.Warning == "" {
		t.Fatalf("dictation-off not surfaced: %+v", st)
	}
}

func TestApplyLineOthers(t *testing.T) {
	st := Status{Engine: EngineSpeechAnalyzer}
	applyLine(&st, []byte(`{"code":"analyzer-off","event":"stt-error","message":"SpeechAnalyzer unavailable; using SFSpeechRecognizer"}`))
	if st.Engine != EngineSFSpeech || st.AppleServers {
		t.Fatalf("analyzer-off: %+v", st)
	}
	applyLine(&st, []byte(`{"event":"auth","speechAuth":"denied"}`))
	if st.SpeechAuth != "denied" {
		t.Fatalf("auth: %+v", st)
	}
	applyLine(&st, []byte(`{"event":"error","message":"could not listen"}`))
	if st.Error != "could not listen" {
		t.Fatalf("error: %+v", st)
	}
	before := st
	applyLine(&st, []byte("not json at all"))
	if st != before {
		t.Fatal("non-JSON line changed status")
	}
}

func TestBackoff(t *testing.T) {
	want := []time.Duration{2, 4, 8, 16, 30, 30, 30}
	for i, w := range want {
		if got := backoff(i); got != w*time.Second {
			t.Errorf("backoff(%d) = %v, want %v", i, got, w*time.Second)
		}
	}
}

func TestChoosePortFallsBackWhenBusy(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	busyPort := busy.Addr().(*net.TCPAddr).Port

	got, err := choosePort("127.0.0.1", busyPort)
	if err != nil || got == busyPort || got == 0 {
		t.Fatalf("choosePort(busy %d) = %d, %v", busyPort, got, err)
	}
	busy.Close()
	if got, _ := choosePort("127.0.0.1", busyPort); got != busyPort {
		t.Fatalf("free preferred port not used: got %d want %d", got, busyPort)
	}
}

func TestProbeRejectsOtherServers(t *testing.T) {
	addr := fakeWyoming(t, `{"asr":[{"name":"faster-whisper"}]}`)
	if err := probe(addr, time.Second); err == nil {
		t.Fatal("probe accepted a non-Apple server")
	}
	addr = fakeWyoming(t, `{"asr":[{"name":"macos-speech"}]}`)
	if err := probe(addr, time.Second); err != nil {
		t.Fatalf("probe rejected our helper: %v", err)
	}
}

// --- lifecycle, with this test binary playing the helper -------------------

// TestMain lets the test binary double as a fake helper: when
// LT_FAKE_SPEECH_HELPER is set it behaves like speech-server (ready line,
// Wyoming "describe" on --stt-port, exit on stdin EOF) instead of testing.
func TestMain(m *testing.M) {
	if mode := os.Getenv("LT_FAKE_SPEECH_HELPER"); mode != "" {
		fakeHelper(mode)
		return
	}
	os.Exit(m.Run())
}

func fakeHelper(mode string) {
	port := 0
	for i, a := range os.Args {
		if a == "--stt-port" && i+1 < len(os.Args) {
			port, _ = strconv.Atoi(os.Args[i+1])
		}
	}
	if mode == "crash" {
		fmt.Println(`{"event":"error","message":"boom"}`)
		os.Exit(3)
	}
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		os.Exit(1)
	}
	go serveDescribe(l, `{"asr":[{"name":"macos-speech"}]}`)
	fmt.Printf(`{"engine":"speechanalyzer","event":"ready","host":"127.0.0.1","language":"en-US","onDevice":true,"speechAuth":"authorized","sttPort":%d,"ttsPort":0}`+"\n", port)
	fmt.Println(`{"code":"dictation-off","event":"stt-error","message":"Using Apple's servers until then."}`)
	io.Copy(io.Discard, os.Stdin) // returns at EOF, like ParentGuard.exitOnStdinEOF
	os.Exit(0)
}

func fakeWyoming(t *testing.T, info string) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go serveDescribe(l, info)
	return l.Addr().String()
}

func serveDescribe(l net.Listener, info string) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go func(c net.Conn) {
			defer c.Close()
			r := bufio.NewReader(c)
			if _, err := r.ReadString('\n'); err != nil {
				return
			}
			fmt.Fprintf(c, `{"type":"info","data_length":%d}`+"\n%s", len(info), info)
		}(c)
	}
}

func newFake(t *testing.T, mode string, onStatus func(Status)) *Server {
	t.Helper()
	t.Setenv("LT_FAKE_SPEECH_HELPER", mode) // inherited by the child process
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return New(Options{
		HelperPath:    exe,
		PreferredPort: -1, // always OS-assigned, so tests never collide with a real helper
		OnStatus:      onStatus,
		backoff:       func(int) time.Duration { return 50 * time.Millisecond },
	})
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestStartReadyStop(t *testing.T) {
	s := newFake(t, "ok", nil)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "ready", func() bool { return s.Status().Ready })
	waitFor(t, "dictation-off", func() bool { return s.Status().AppleServers })

	st := s.Status()
	if !st.Running || st.Port == 0 || st.Engine != EngineSpeechAnalyzer {
		t.Fatalf("status after ready: %+v", st)
	}
	if err := probe(s.Addr(), time.Second); err != nil {
		t.Fatalf("Addr() not answering: %v", err)
	}

	// A long grace period: if Stop returns well inside it, closing stdin
	// ended the helper by itself (no kill was needed).
	s.opts.stopGrace = 20 * time.Second
	start := time.Now()
	s.Stop()
	if time.Since(start) > 10*time.Second {
		t.Fatalf("Stop took %v: stdin close didn't end the helper", time.Since(start))
	}
	if st := s.Status(); st.Running || st.Ready {
		t.Fatalf("still running after Stop: %+v", st)
	}
}

func TestCrashRestartsWithBackoff(t *testing.T) {
	s := newFake(t, "crash", nil)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "3 restarts", func() bool { return s.Status().Restarts >= 3 })
	if s.Status().Error != "boom" {
		t.Fatalf("helper's error not reported: %+v", s.Status())
	}
	s.Stop()
	n := s.Status().Restarts
	time.Sleep(200 * time.Millisecond)
	if s.Status().Restarts != n || s.Status().Running {
		t.Fatal("kept restarting after Stop")
	}
}

func TestMissingHelper(t *testing.T) {
	s := New(Options{HelperPath: "/nonexistent/lucidtype-speech", PreferredPort: -1,
		backoff: func(int) time.Duration { return time.Hour }})
	if err := s.Start(); err == nil {
		t.Fatal("Start succeeded with no helper binary")
	}
	defer s.Stop()
	if st := s.Status(); st.Running || st.Error == "" {
		t.Fatalf("missing helper not reported: %+v", st)
	}
	if Available("/nonexistent/lucidtype-speech") {
		t.Fatal("Available true with no helper")
	}
}

// AppleServers must follow the CURRENT path, not stick after one warning:
// T.J. turns Dictation on later → the next dictation clears the notice.
func TestAppleServersTracksCurrentPath(t *testing.T) {
	st := Status{}
	applyLine(&st, []byte(`{"code":"dictation-off","event":"stt-error","message":"Using Apple's servers until then."}`))
	applyLine(&st, []byte(`{"engine":"sfspeech","event":"stt-path","onDevice":false}`))
	if !st.AppleServers {
		t.Fatal("server path not flagged")
	}
	applyLine(&st, []byte(`{"engine":"sfspeech","event":"stt-path","onDevice":true}`))
	if st.AppleServers || !st.OnDevice {
		t.Fatalf("on-device transcription didn't clear the flag: %+v", st)
	}

	// A new helper process (ready) starts from its own state, not the old one's.
	st.AppleServers = true
	applyLine(&st, []byte(`{"engine":"speechanalyzer","event":"ready","onDevice":true,"sttPort":1}`))
	if st.AppleServers {
		t.Fatal("ready didn't reset the flag")
	}
	// ...except when the new one can't run on-device at all.
	applyLine(&st, []byte(`{"engine":"sfspeech","event":"ready","onDevice":false,"sttPort":1}`))
	if !st.AppleServers {
		t.Fatal("ready with an off-device-only recognizer not flagged")
	}
}
