//go:build darwin

// Package speech runs LucidType's Apple-speech fallback on macOS: a small
// Swift helper (native/mac/speech-server.swift, from Bedrock Panel) that
// turns Apple's built-in speech recognition into a local Wyoming server,
// the same protocol LucidType already speaks to faster-whisper/Parakeet.
// So the transcriber just points at 127.0.0.1:<Status().Port> instead of
// the user's server. Nothing else in the dictation path changes.
//
// This package starts the helper, reads its status lines, health-checks
// it, restarts it with a backoff if it dies, and stops it at quit.
//
// # When it's offered
//
// Available() is false below macOS 26. There the helper falls back to the
// older recognizer, which Bedrock measured missing 10–25% of short
// dictation lines, so the option stays hidden ("needs macOS 26, or a
// speech server").
//
// # What the UI must say plainly
//
// Status().AppleServers: on-device recognition isn't possible (Dictation
// is off in System Settings) and audio is going to Apple's servers. For a
// tool whose point is local speech, the user must be told, not left to
// guess. (On macOS 26 the main engine is on-device and doesn't need
// Dictation; this can still happen if that engine fails 3 times and the
// helper drops to the older one.)
package speech

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// DefaultPort is the STT port LucidType's helper prefers. Not Wyoming's
// usual 10300: Bedrock Panel's own copy of this helper uses that on the
// same Mac, and the two must never collide.
const DefaultPort = 10310

// HelperName is the helper's file name, next to LucidType's executable in
// the app bundle (LucidType.app/Contents/MacOS/).
const HelperName = "lucidtype-speech"

// Options configure a Server. Zero values are fine.
type Options struct {
	HelperPath    string        // default: HelperName next to our own executable
	Language      string        // e.g. "en-US"; "" = the Mac's language
	PreferredPort int           // 0 = DefaultPort; busy or negative → any free port
	OnStatus      func(Status)  // called on every change (from a background goroutine)
	Log           func(string)  // helper diagnostics; default: discard
	probeTimeout  time.Duration // tests shorten these
	stopGrace     time.Duration
	backoff       func(int) time.Duration
}

// Server manages one helper process.
type Server struct {
	opts Options

	mu       sync.Mutex
	st       Status
	wanted   bool
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	exited   chan struct{} // closed when the current process exits
	restartT *time.Timer
}

// Available reports whether to offer the Apple-speech option at all:
// macOS 26 or newer, and the helper binary is present.
func Available(helperPath string) bool {
	if macOSMajor() < 26 {
		return false
	}
	if helperPath == "" {
		helperPath = DefaultHelperPath()
	}
	fi, err := os.Stat(helperPath)
	return err == nil && !fi.IsDir()
}

// DefaultHelperPath is HelperName in the same folder as our executable.
func DefaultHelperPath() string {
	exe, err := os.Executable()
	if err != nil {
		return HelperName
	}
	return filepath.Join(filepath.Dir(exe), HelperName)
}

// macOSMajor reads the macOS version (e.g. 26 for "26.1") from the
// kernel. 0 if unknown.
func macOSMajor() int {
	v, err := syscall.Sysctl("kern.osproductversion")
	if err != nil {
		return 0
	}
	major, _, _ := strings.Cut(v, ".")
	n, _ := strconv.Atoi(major)
	return n
}

// New prepares a Server; nothing runs until Start.
func New(opts Options) *Server {
	if opts.HelperPath == "" {
		opts.HelperPath = DefaultHelperPath()
	}
	if opts.PreferredPort == 0 {
		opts.PreferredPort = DefaultPort
	}
	if opts.Log == nil {
		opts.Log = func(string) {}
	}
	if opts.probeTimeout == 0 {
		opts.probeTimeout = 3 * time.Second
	}
	if opts.stopGrace == 0 {
		opts.stopGrace = 1500 * time.Millisecond
	}
	if opts.backoff == nil {
		opts.backoff = backoff
	}
	return &Server{opts: opts, st: Status{Host: "127.0.0.1"}}
}

// Start launches the helper and keeps it running (restarting with a
// backoff if it exits) until Stop. Returns an error only if the helper
// binary can't be started at all; readiness arrives later via OnStatus.
func (s *Server) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.wanted {
		return nil
	}
	s.wanted = true
	return s.launchLocked()
}

// Stop shuts the helper down and stops restarting it. It closes the
// helper's stdin (the helper exits on that), and kills it if it hasn't
// gone after a short grace period. Waits until it's gone.
func (s *Server) Stop() {
	s.mu.Lock()
	s.wanted = false
	if s.restartT != nil {
		s.restartT.Stop()
		s.restartT = nil
	}
	cmd, stdin, exited := s.cmd, s.stdin, s.exited
	s.mu.Unlock()

	if cmd == nil {
		return
	}
	_ = stdin.Close()
	select {
	case <-exited:
	case <-time.After(s.opts.stopGrace):
		_ = cmd.Process.Kill()
		<-exited
	}
}

// Status is a snapshot of the helper's current state.
func (s *Server) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st
}

// Addr is "127.0.0.1:<port>", for the Wyoming transcriber. Only valid when
// Status().Ready.
func (s *Server) Addr() string {
	st := s.Status()
	return net.JoinHostPort(st.Host, strconv.Itoa(st.Port))
}

// publishLocked stamps the time and tells the UI. Called with s.mu held;
// the callback runs on its own goroutine so it can call Status() freely.
func (s *Server) publishLocked() {
	s.st.Since = time.Now()
	if cb := s.opts.OnStatus; cb != nil {
		st := s.st
		go cb(st)
	}
}

// launchLocked starts one helper process. Called with s.mu held.
func (s *Server) launchLocked() error {
	if !s.wanted || s.cmd != nil {
		return nil
	}
	port, err := choosePort(s.st.Host, s.opts.PreferredPort)
	if err != nil {
		s.failLocked(err.Error())
		return err
	}
	args := []string{"--host", s.st.Host, "--stt-port", strconv.Itoa(port),
		"--tts-port", "0"} // 0 = no TTS listener (our change to the helper)
	if s.opts.Language != "" {
		args = append(args, "--language", s.opts.Language)
	}

	// Run the helper DIRECTLY, never through a shell: no quoting surprises,
	// and nothing in Language can be interpreted as a command.
	cmd := exec.Command(s.opts.HelperPath, args...)
	stdin, err := cmd.StdinPipe() // kept open: the helper exits when it closes
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		err = fmt.Errorf("speech: starting helper %s: %w", s.opts.HelperPath, err)
		s.failLocked(err.Error())
		return err
	}

	s.cmd, s.stdin, s.exited = cmd, stdin, make(chan struct{})
	s.st.Running, s.st.Ready, s.st.Port = true, false, port
	s.st.Error = ""
	s.publishLocked()

	go s.readStatus(cmd, stdout)
	go s.readDiagnostics(stderr)
	go s.wait(cmd, s.exited)
	return nil
}

// failLocked records a start failure and schedules a retry.
func (s *Server) failLocked(msg string) {
	s.st.Running, s.st.Ready, s.st.Error = false, false, msg
	s.publishLocked()
	s.scheduleRestartLocked()
}

// readStatus turns the helper's stdout lines into Status changes.
func (s *Server) readStatus(cmd *exec.Cmd, stdout io.Reader) {
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024) // the ready line lists every voice: big
	for sc.Scan() {
		line := sc.Bytes()
		s.mu.Lock()
		if s.cmd != cmd { // a stale process's leftovers
			s.mu.Unlock()
			return
		}
		ready := applyLine(&s.st, line)
		addr := net.JoinHostPort(s.st.Host, strconv.Itoa(s.st.Port))
		if !ready {
			s.publishLocked()
		}
		s.mu.Unlock()
		if !ready {
			s.opts.Log("helper: " + string(line))
			continue
		}

		// "ready" isn't proof (see choosePort): confirm it answers.
		err := probe(addr, s.opts.probeTimeout)
		s.mu.Lock()
		if s.cmd == cmd {
			if err != nil {
				s.st.Error = err.Error()
				s.opts.Log(err.Error() + "; restarting helper")
				_ = cmd.Process.Kill() // wait() then schedules the restart
			} else {
				s.st.Ready = true
				s.st.Restarts = 0
				s.opts.Log(fmt.Sprintf("helper ready on %s (%s, on-device %v)", addr, s.st.Engine, s.st.OnDevice))
			}
			s.publishLocked()
		}
		s.mu.Unlock()
	}
}

func (s *Server) readDiagnostics(stderr io.Reader) {
	sc := bufio.NewScanner(stderr)
	for sc.Scan() {
		if t := strings.TrimSpace(sc.Text()); t != "" {
			s.opts.Log("helper: " + t)
		}
	}
}

// wait reaps the process and, unless we're stopping, restarts it.
func (s *Server) wait(cmd *exec.Cmd, exited chan struct{}) {
	err := cmd.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	close(exited)
	if s.cmd != cmd {
		return
	}
	s.cmd, s.stdin = nil, nil
	s.st.Running, s.st.Ready = false, false
	if s.wanted {
		if err != nil {
			s.opts.Log(fmt.Sprintf("helper exited (%v)", err))
		} else {
			s.opts.Log("helper exited")
		}
		s.publishLocked()
		s.scheduleRestartLocked()
		return
	}
	s.publishLocked()
}

// scheduleRestartLocked launches again after the backoff for this attempt.
func (s *Server) scheduleRestartLocked() {
	if !s.wanted || s.restartT != nil {
		return
	}
	d := s.opts.backoff(s.st.Restarts)
	s.st.Restarts++
	s.restartT = time.AfterFunc(d, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.restartT = nil
		_ = s.launchLocked()
	})
}
