package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

func TestNormalizeClaudeModel(t *testing.T) {
	for in, want := range map[string]string{"": "haiku", "bogus": "haiku", "haiku": "haiku", "sonnet": "sonnet", "default": "default"} {
		if got := normalizeClaudeModel(in); got != want {
			t.Errorf("normalizeClaudeModel(%q) = %q, want %q", in, got, want)
		}
	}
}

// Low effort is always passed; --model only when a model is chosen.
func TestClaudeModelArgs(t *testing.T) {
	cases := map[string]string{
		"":        "--model haiku --effort low",
		"haiku":   "--model haiku --effort low",
		"sonnet":  "--model sonnet --effort low",
		"default": "--effort low",
	}
	for in, want := range cases {
		if got := strings.Join(claudeModelArgs(in), " "); got != want {
			t.Errorf("claudeModelArgs(%q) = %q, want %q", in, got, want)
		}
	}
}

// The kept process must keep the plain text-in/text-out lockdown and run in
// streaming mode with the frame prompt and the chosen model.
func TestClaudeKeepArgs(t *testing.T) {
	got := strings.Join(claudeKeepArgs(claudeKeepKey{model: "sonnet", frame: "FRAME"}), "|")
	for _, want := range []string{"-p|--safe-mode|--tools||--strict-mcp-config|--no-session-persistence",
		"--system-prompt|FRAME", "--input-format|stream-json", "--output-format|stream-json", "--verbose", "--model|sonnet|--effort|low"} {
		if !strings.Contains(got, want) {
			t.Errorf("claudeKeepArgs is missing %q: %s", want, got)
		}
	}
}

func TestDefaultClaudeFramePrompt(t *testing.T) {
	p := defaultClaudeFramePrompt()
	if !strings.Contains(p, "<instructions>") || !strings.Contains(p, "<text>") || p != strings.TrimSpace(p) {
		t.Errorf("frame prompt must describe both tags and be trimmed: %q", p)
	}
	// The shipped frame prompt is NOT copied into the config: a saved copy
	// would never pick up a later fix to claude_frame_prompt.txt. An empty
	// setting means "use the shipped one".
	if DefaultConfig().ClaudeFramePrompt != "" || DefaultConfig().ClaudeModel != claudeModelHaiku {
		t.Error("DefaultConfig must leave the frame prompt empty and choose Haiku")
	}
	if key, err := claudeKeepKeyFor("", "", ""); err == nil && key.frame != p {
		t.Error("an empty frame prompt setting must mean the shipped one")
	}
}

func TestClaudeFramedMessage(t *testing.T) {
	got := claudeFramedMessage("  Fix it.\n", "some text")
	want := "<instructions>\nFix it.\n</instructions>\n<text>\nsome text\n</text>"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// The size check, with numbers measured on 2026-12-17 (Claude Code 2.1.352).
func TestClaudeInputLooksLeaked(t *testing.T) {
	// First request of a process: 1646 tokens for a 1758-byte message.
	over := claudeOverheadFrom(1646, 1758)
	if over < 900 || over > 1050 {
		t.Fatalf("overhead = %d, expected about 970", over)
	}
	clean := []struct{ in, bytes int }{
		{1752, 1721}, // Cleanup prompt + a short text, after a reset
		{1460, 1025}, // a style prompt + a short text, after a reset
		{1848, 2040}, // Cleanup prompt + a long dictation
		{1410, 850},  // a short custom prompt
		{2240, 3000}, // a long text
	}
	for _, c := range clean {
		if claudeInputLooksLeaked(over, c.in, c.bytes) {
			t.Errorf("clean request flagged: %d tokens for %d bytes", c.in, c.bytes)
		}
	}
	// Three earlier Cleanup requests still in the conversation (no reset).
	if !claudeInputLooksLeaked(over, 1752+3*800, 1721) {
		t.Error("a conversation that kept three earlier requests was not flagged")
	}
}

// fakeClaude plays Claude Code's side of the streaming protocol. It keeps a
// "conversation" (the texts it has been sent since the last reset) so the
// tests can see exactly what a leak would look like. clearWorks=false is a
// Claude Code where "/clear" is no longer a command.
type fakeClaude struct {
	in         *io.PipeReader
	msgs       chan claudeStreamMsg
	clearWorks bool
	session    int
	history    []string
}

func newFakeClaude(clearWorks bool) (*claudeSession, *fakeClaude, *io.PipeWriter) {
	pr, pw := io.Pipe()
	f := &fakeClaude{in: pr, msgs: make(chan claudeStreamMsg, 16), clearWorks: clearWorks}
	go f.run()
	return &claudeSession{w: pw, msgs: f.msgs}, f, pw
}

func (f *fakeClaude) sessionID() string { return "session-" + string(rune('a'+f.session)) }

func (f *fakeClaude) run() {
	defer close(f.msgs)
	sc := bufio.NewScanner(f.in)
	for sc.Scan() {
		var req struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &req) != nil {
			continue
		}
		content := req.Message.Content
		if content == "/clear" && f.clearWorks {
			f.history = nil
			f.msgs <- claudeStreamMsg{Type: "conversation_reset", Trigger: "clear", SessionID: f.sessionID()}
			f.session++
			f.msgs <- claudeStreamMsg{Type: "result", Subtype: "success", SessionID: f.sessionID()}
			continue
		}
		// An ordinary message: the model sees the whole conversation.
		f.history = append(f.history, content)
		m := claudeStreamMsg{Type: "result", Subtype: "success", SessionID: f.sessionID(),
			Result: "answer to: " + strings.Join(f.history, " + ")}
		m.Usage.Input = 960 + len(strings.Join(f.history, ""))*10/26
		m.Usage.Output = 20
		f.msgs <- m
	}
}

// replyOnWrite stands in for Claude's input pipe in the tests below: the
// canned reply arrives only AFTER the request is written, the way a real
// answer does. (A reply queued before the request would be thrown away as a
// stale line, and the test would pass or fail on the timeout instead.)
type replyOnWrite struct {
	msgs  chan claudeStreamMsg
	reply claudeStreamMsg
}

func (r replyOnWrite) Write(p []byte) (int, error) {
	r.msgs <- r.reply
	return len(p), nil
}

func testCtx(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// Twenty requests through one session: each answer must contain only its own
// text, never an earlier one.
func TestClaudeSessionNoLeakAcrossRequests(t *testing.T) {
	s, _, pw := newFakeClaude(true)
	defer pw.Close()
	ctx := testCtx(t)
	for i := 0; i < 20; i++ {
		text := "text number " + string(rune('A'+i))
		m, err := s.ask(ctx, text)
		if err != nil {
			t.Fatalf("request %d: %v", i+1, err)
		}
		if m.Result != "answer to: "+text {
			t.Fatalf("request %d got earlier text mixed in: %q", i+1, m.Result)
		}
		if err := s.reset(ctx); err != nil {
			t.Fatalf("reset %d: %v", i+1, err)
		}
	}
	if s.served != 20 {
		t.Errorf("served = %d, want 20", s.served)
	}
}

// If "/clear" stops being a command, it reaches the model as text. The reset
// must report that, so the caller throws the process away.
func TestClaudeSessionDetectsBrokenReset(t *testing.T) {
	s, _, pw := newFakeClaude(false)
	defer pw.Close()
	ctx := testCtx(t)
	if _, err := s.ask(ctx, "first text"); err != nil {
		t.Fatal(err)
	}
	if err := s.reset(ctx); err == nil {
		t.Fatal("a reset that the model answered as ordinary text was accepted")
	}
}

// An answer from a conversation other than the one the reset announced is
// refused, even if everything else looks fine.
func TestClaudeSessionRefusesWrongConversation(t *testing.T) {
	msgs := make(chan claudeStreamMsg, 4)
	reply := claudeStreamMsg{Type: "result", Subtype: "success", SessionID: "some-older-session", Result: "x"}
	s := &claudeSession{w: replyOnWrite{msgs, reply}, msgs: msgs, session: "session-after-reset"}
	if _, err := s.ask(testCtx(t), "text"); err == nil || !strings.Contains(err.Error(), "unexpected conversation") {
		t.Fatalf("want the wrong-conversation error, got %v", err)
	}
}

// A request that carries clearly more than its own size is refused.
func TestClaudeSessionRefusesOversizedRequest(t *testing.T) {
	msgs := make(chan claudeStreamMsg, 4)
	m := claudeStreamMsg{Type: "result", Subtype: "success", Result: "x"}
	m.Usage.CacheCreate = 960 + 4000 // a 100-byte message can't explain 4000 tokens
	s := &claudeSession{w: replyOnWrite{msgs, m}, msgs: msgs, overhead: 960}
	if _, err := s.ask(testCtx(t), strings.Repeat("a", 100)); err == nil || !strings.Contains(err.Error(), "earlier text may have been included") {
		t.Fatalf("want the oversized-request error, got %v", err)
	}
}

// Errors from Claude (sign-in expired, network down after sleep, a refused
// request) come back as a result with is_error set: never an answer.
func TestClaudeSessionErrorResult(t *testing.T) {
	msgs := make(chan claudeStreamMsg, 4)
	reply := claudeStreamMsg{Type: "result", Subtype: "success", IsError: true, Result: "API Error: connection lost"}
	s := &claudeSession{w: replyOnWrite{msgs, reply}, msgs: msgs}
	if _, err := s.ask(testCtx(t), "text"); err == nil || !strings.Contains(err.Error(), "connection lost") {
		t.Fatalf("want the API error, got %v", err)
	}
}

// The process ending mid-request, and the time running out, are both errors.
func TestClaudeSessionGoneAndTimeout(t *testing.T) {
	msgs := make(chan claudeStreamMsg)
	s := &claudeSession{w: io.Discard, msgs: msgs}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := s.ask(ctx, "text"); err == nil {
		t.Fatal("a request with no answer must time out")
	}
	close(msgs)
	if _, err := s.ask(testCtx(t), "text"); err != errClaudeGone {
		t.Fatalf("want errClaudeGone, got %v", err)
	}
}

// A stale line left over from an abandoned request must not be taken for the
// answer to the next one.
func TestClaudeSessionDrainsStaleLines(t *testing.T) {
	s, f, pw := newFakeClaude(true)
	defer pw.Close()
	f.msgs <- claudeStreamMsg{Type: "result", Subtype: "success", Result: "STALE"}
	m, err := s.ask(testCtx(t), "fresh text")
	if err != nil || m.Result != "answer to: fresh text" {
		t.Fatalf("got %q, %v", m.Result, err)
	}
}

// A config saved before these settings existed gets Haiku and the shipped
// frame prompt.
func TestLoadConfigClaudeDefaults(t *testing.T) {
	var c Config
	if err := json.Unmarshal([]byte(`{"claude_token":"t"}`), &c); err != nil {
		t.Fatal(err)
	}
	if normalizeClaudeModel(c.ClaudeModel) != claudeModelHaiku {
		t.Error("a missing claude_model must mean Haiku")
	}
}

// The open Claude gets half of the time a request has left, so a hang still
// leaves time for a freshly started Claude.
func TestKeptClaudeShare(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if d := keptClaudeShare(ctx); d < 14*time.Second || d > 15*time.Second {
		t.Errorf("share of a 30 s request = %v, want about 15 s", d)
	}
	if d := keptClaudeShare(context.Background()); d != 15*time.Second {
		t.Errorf("share with no deadline = %v, want 15 s", d)
	}
}
