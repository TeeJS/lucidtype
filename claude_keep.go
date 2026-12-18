// claude_keep.go: one Claude Code process, started with LucidType and kept
// open, that serves every Cleanup and Rewrite request.
//
// Why (charter: docs/ai-speed-charter.md). The old way started a new
// `claude -p` for every request, and about 1.5 s of each request was Claude
// Code starting up. A process that is already running answers in the time
// the model itself takes (about 0.7 s on Haiku).
//
// How it works:
//   - The process runs in Claude Code's streaming mode: one JSON object per
//     line on stdin (a request) and stdout (what happened). It stays alive
//     between requests.
//   - Its system prompt is a short fixed "frame" (claude_frame_prompt.txt).
//     The Cleanup or style prompt travels WITH each text, so one process
//     serves Cleanup and every style, and switching style costs nothing.
//   - After every answer we send "/clear", which wipes the conversation. That
//     matters for accuracy: without it, each new text would be sent along
//     with all the earlier ones. We don't trust the reset, we check it (see
//     reset and checkAnswer).
//   - Anything unexpected (the process died, an error came back, the reset
//     can't be confirmed) throws the process away. The caller then does that
//     one request with a freshly started Claude (runClaudeCLI), so a problem
//     here costs time, never a wrong paste.
//
// EDR notes: the same claude.exe as before, started directly, no shell, no
// window, no network port. The only new thing is that it stays running.
package main

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os/exec"
	"strings"
	"time"
)

// ---- which Claude model ----

// Values of the claude_model setting. "default" means "don't pass --model":
// Claude Code then uses whatever model the user last picked in it, which is
// usually a big, slow one. That was the only behaviour before this setting.
const (
	claudeModelHaiku   = "haiku"
	claudeModelSonnet  = "sonnet"
	claudeModelDefault = "default"
)

// claudeModelChoices is the order and wording of the model list in Settings.
// The times are typical, measured 2026-12-17 (60 requests per model).
var claudeModelChoices = []struct{ ID, Label string }{
	{claudeModelHaiku, "Haiku (fastest, about 0.7 s)"},
	{claudeModelSonnet, "Sonnet (most accurate, about 1 s)"},
	{claudeModelDefault, "Claude Code's own default (slowest)"},
}

// normalizeClaudeModel maps anything unknown or empty to Haiku, the default
// T.J. chose (2026-12-17).
func normalizeClaudeModel(m string) string {
	switch m {
	case claudeModelSonnet, claudeModelDefault:
		return m
	}
	return claudeModelHaiku
}

// claudeModelArgs are the flags that pick the model. Low effort is always
// passed: these models decide for themselves whether to "think" before
// answering, that thinking was most of the wait on slow requests, and it
// cannot be switched off outright. Low effort is the strongest hint there is.
func claudeModelArgs(model string) []string {
	if m := normalizeClaudeModel(model); m != claudeModelDefault {
		return []string{"--model", m, "--effort", "low"}
	}
	return []string{"--effort", "low"}
}

// ---- the frame prompt ----

// The frame prompt is the kept process's system prompt. It lives in a data
// file (prompts are data, never Go code); the embedded copy is only the
// shipped default, and config.json's claude_frame_prompt overrides it.
//
//go:embed claude_frame_prompt.txt
var defaultClaudeFramePromptRaw string

func defaultClaudeFramePrompt() string { return strings.TrimSpace(defaultClaudeFramePromptRaw) }

// claudeFramedMessage is one request: the mode's prompt and the user's text,
// each in the tags the frame prompt describes.
func claudeFramedMessage(prompt, text string) string {
	return "<instructions>\n" + strings.TrimSpace(prompt) + "\n</instructions>\n<text>\n" + text + "\n</text>"
}

// ---- the streaming protocol ----

// claudeStreamMsg is the part of a stdout line we read. Claude Code prints
// many kinds of lines; we only act on two:
//
//	"result"              a request finished (an answer, or a reset)
//	"conversation_reset"  the conversation was wiped ("/clear" worked)
type claudeStreamMsg struct {
	Type      string `json:"type"`
	Subtype   string `json:"subtype"`
	IsError   bool   `json:"is_error"`
	Result    string `json:"result"`
	SessionID string `json:"session_id"`
	Trigger   string `json:"trigger"`
	Usage     struct {
		Input       int `json:"input_tokens"`
		CacheCreate int `json:"cache_creation_input_tokens"`
		CacheRead   int `json:"cache_read_input_tokens"`
		Output      int `json:"output_tokens"`
	} `json:"usage"`
}

// inputTokens is everything Claude was sent for this request: the frame
// prompt, our message, and (if a reset ever failed) any earlier messages.
func (m claudeStreamMsg) inputTokens() int {
	return m.Usage.Input + m.Usage.CacheCreate + m.Usage.CacheRead
}

// claudeSession speaks the protocol over a writer (the process's stdin) and
// a channel of parsed stdout lines. It knows nothing about processes, so the
// tests drive it with a fake Claude.
type claudeSession struct {
	w    io.Writer
	msgs <-chan claudeStreamMsg // closed when the process's output ends

	session  string // the conversation the next answer must belong to ("" = first request)
	overhead int    // tokens that aren't our message, learned from the first answer (0 = not yet)
	served   int
}

var errClaudeGone = errors.New("the open Claude process ended")

// send writes one user message as a JSON line.
func (s *claudeSession) send(content string) error {
	b, err := json.Marshal(map[string]any{
		"type":    "user",
		"message": map[string]string{"role": "user", "content": content},
	})
	if err != nil {
		return err
	}
	_, err = s.w.Write(append(b, '\n'))
	return err
}

// next waits for the next line of the wanted type.
func (s *claudeSession) next(ctx context.Context, wantType string) (claudeStreamMsg, error) {
	for {
		select {
		case m, ok := <-s.msgs:
			if !ok {
				return claudeStreamMsg{}, errClaudeGone
			}
			if m.Type == wantType {
				return m, nil
			}
		case <-ctx.Done():
			return claudeStreamMsg{}, ctx.Err()
		}
	}
}

// ask sends one framed request and returns Claude's answer, after checking
// that the answer really is from a clean conversation.
func (s *claudeSession) ask(ctx context.Context, content string) (claudeStreamMsg, error) {
	// Nothing should be waiting; if something is, it's left over from a
	// request we gave up on, and it must not be mistaken for this answer.
	for drained := false; !drained; {
		select {
		case _, ok := <-s.msgs:
			if !ok {
				return claudeStreamMsg{}, errClaudeGone
			}
		default:
			drained = true
		}
	}
	if err := s.send(content); err != nil {
		return claudeStreamMsg{}, fmt.Errorf("couldn't send to the open Claude: %w", err)
	}
	m, err := s.next(ctx, "result")
	if err != nil {
		return claudeStreamMsg{}, err
	}
	if err := s.checkAnswer(m, len(content)); err != nil {
		return claudeStreamMsg{}, err
	}
	s.served++
	return m, nil
}

// checkAnswer decides whether an answer can be trusted.
func (s *claudeSession) checkAnswer(m claudeStreamMsg, contentBytes int) error {
	if m.IsError || m.Subtype != "success" {
		detail := strings.TrimSpace(m.Result)
		if len(detail) > 300 {
			detail = detail[:300]
		}
		return fmt.Errorf("the open Claude returned an error: %s", detail)
	}
	// After a reset Claude starts a new conversation with a new id, and the
	// reset told us that id. An answer from any other conversation means the
	// earlier texts may still have been in it.
	if s.session != "" && m.SessionID != s.session {
		return fmt.Errorf("the open Claude answered from an unexpected conversation (reset not confirmed)")
	}
	// Second check, on size: Claude reports how much it was sent. Learn the
	// fixed part from the first answer of this process (nothing can have
	// piled up yet), then refuse an answer that was sent clearly more than
	// the fixed part plus this message.
	in := m.inputTokens()
	if s.overhead == 0 {
		s.overhead = claudeOverheadFrom(in, contentBytes)
	} else if claudeInputLooksLeaked(s.overhead, in, contentBytes) {
		return fmt.Errorf("the open Claude was sent %d tokens for a %d-byte request (expected about %d): earlier text may have been included",
			in, contentBytes, s.overhead+contentBytes*10/26)
	}
	return nil
}

// claudeOverheadFrom estimates the tokens that aren't our message (the frame
// prompt and Claude Code's own wrapping). Measured: these prompts run about
// 2.6 bytes per token.
func claudeOverheadFrom(inputTokens, contentBytes int) int {
	o := inputTokens - contentBytes*10/26
	if o < 1 {
		o = 1
	}
	return o
}

// claudeInputLooksLeaked reports whether a request was sent clearly more
// than its own size explains. It is deliberately loose (a false alarm costs
// the user a slow request): 2 bytes per token is denser than any text we
// measured, and 550 covers the ~120 tokens a reset itself adds. A leaked
// earlier request is at least a whole prompt (400+ tokens) plus its text and
// answer, so real leaks of any size that matters still trip it.
func claudeInputLooksLeaked(overhead, inputTokens, contentBytes int) bool {
	return inputTokens > overhead+550+contentBytes/2
}

// reset wipes the conversation and confirms that it happened. Claude Code
// answers "/clear" with a conversation_reset line and then a result that
// used no tokens at all. If "/clear" ever stopped being a command (it is not
// documented for streaming input), it would reach the model as ordinary text
// and that result WOULD use tokens: so this check catches it.
func (s *claudeSession) reset(ctx context.Context) error {
	if err := s.send("/clear"); err != nil {
		return err
	}
	sawReset := false
	for {
		select {
		case m, ok := <-s.msgs:
			if !ok {
				return errClaudeGone
			}
			switch m.Type {
			case "conversation_reset":
				sawReset = m.Trigger == "clear"
			case "result":
				if !sawReset || m.IsError || m.inputTokens() != 0 || m.Usage.Output != 0 || m.SessionID == "" {
					return errors.New("the reset was not confirmed")
				}
				if m.SessionID == s.session {
					return errors.New("the reset did not start a new conversation")
				}
				s.session = m.SessionID
				return nil
			}
		case <-ctx.Done():
			return errors.New("the reset timed out")
		}
	}
}

// ---- the kept process ----

// claudeKeepKey is everything the process was started with. If any of it
// changes in Settings, the process is replaced.
type claudeKeepKey struct{ exe, model, token, frame string }

type keptClaude struct {
	key  claudeKeepKey
	cmd  *exec.Cmd
	in   io.WriteCloser
	sess *claudeSession
}

// claudeKeep holds the one kept process. busy is a one-slot lock: whoever
// puts a value in it owns the process until they take the value out. (A
// channel rather than a sync.Mutex because the lock is released by a
// different goroutine than the one that took it: the reset runs in the
// background after the answer has already been handed back.)
var claudeKeep = struct {
	busy chan struct{}
	p    *keptClaude
}{busy: make(chan struct{}, 1)}

// claudeKeepArgs is how the kept process is started: the same plain
// text-in/text-out lockdown as claudeArgs, plus streaming in and out.
// (--verbose is required by --output-format stream-json.)
func claudeKeepArgs(key claudeKeepKey) []string {
	args := append([]string{}, claudeArgs...)
	args = append(args, "--system-prompt", key.frame,
		"--input-format", "stream-json", "--output-format", "stream-json", "--verbose")
	return append(args, claudeModelArgs(key.model)...)
}

// startKeptClaude starts the process. It returns at once; Claude Code
// finishes starting up in the background, and a request sent meanwhile
// simply waits in its stdin.
func startKeptClaude(key claudeKeepKey) (*keptClaude, error) {
	// context.Background: this process outlives any one request.
	cmd := newCLICommand(context.Background(), key.exe, claudeKeepArgs(key)...)
	cmd.Env = claudeEnv(cliBaseEnv(), key.token)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("Claude didn't start: %w", err)
	}
	// If LucidType crashes, the operating system closes this child too.
	tieChildToUs(cmd)

	msgs := make(chan claudeStreamMsg, 16)
	go func() {
		defer close(msgs)
		// ReadBytes has no line-length limit; Claude's first line (its list
		// of abilities) is long.
		r := bufio.NewReaderSize(out, 64*1024)
		for {
			line, err := r.ReadBytes('\n')
			if len(line) > 0 {
				var m claudeStreamMsg
				if json.Unmarshal(line, &m) == nil && (m.Type == "result" || m.Type == "conversation_reset") {
					msgs <- m
				}
			}
			if err != nil {
				break
			}
		}
		_ = cmd.Wait()
	}()
	log.Printf("claude (open): started, model=%s", normalizeClaudeModel(key.model))
	return &keptClaude{key: key, cmd: cmd, in: in, sess: &claudeSession{w: in, msgs: msgs}}, nil
}

// stop ends the process: close its stdin (Claude Code exits on that), and
// kill it if it is still there a moment later.
func (p *keptClaude) stop() {
	if p == nil {
		return
	}
	_ = p.in.Close()
	if p.cmd.Process != nil {
		proc := p.cmd.Process
		time.AfterFunc(2*time.Second, func() { _ = proc.Kill() })
	}
}

// dropKeptClaude throws the current process away. Caller holds busy.
func dropKeptClaude() {
	claudeKeep.p.stop()
	claudeKeep.p = nil
}

// claudeKeepKeyFor builds the key from the live settings.
func claudeKeepKeyFor(model, token, frame string) (claudeKeepKey, error) {
	exe, err := findCLI("claude")
	if err != nil {
		return claudeKeepKey{}, err
	}
	if strings.TrimSpace(frame) == "" {
		frame = defaultClaudeFramePrompt()
	}
	return claudeKeepKey{exe: exe, model: normalizeClaudeModel(model), token: strings.TrimSpace(token), frame: strings.TrimSpace(frame)}, nil
}

// keptClaudeClean runs one request through the kept process. Any error
// means "this request was not answered here": the caller falls back to a
// freshly started Claude (unless the time is up).
func keptClaudeClean(ctx context.Context, key claudeKeepKey, prompt, text string) (string, error) {
	select {
	case claudeKeep.busy <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	release := func() { <-claudeKeep.busy }

	if claudeKeep.p == nil || claudeKeep.p.key != key {
		dropKeptClaude()
		p, err := startKeptClaude(key)
		if err != nil {
			release()
			return "", err
		}
		claudeKeep.p = p
	}
	p := claudeKeep.p
	start := time.Now()
	// The open Claude gets only part of the request's time. If it hangs
	// instead of failing (say, right after the PC wakes from sleep), there
	// must be time left to redo the request with a freshly started Claude.
	askCtx, cancelAsk := context.WithTimeout(ctx, keptClaudeShare(ctx))
	m, err := p.sess.ask(askCtx, claudeFramedMessage(prompt, text))
	cancelAsk()
	if err != nil {
		// The process is in an unknown state: replace it, in the background,
		// so the next request finds a ready one.
		dropKeptClaude()
		go func() {
			defer release()
			if np, e := startKeptClaude(key); e == nil {
				claudeKeep.p = np
			} else {
				log.Printf("claude (open): couldn't restart: %v", e)
			}
		}()
		return "", err
	}
	log.Printf("claude (open, %s): %.2fs, sent %d tokens for %d bytes, answer %d tokens, request %d of this process",
		key.model, time.Since(start).Seconds(), m.inputTokens(), len(prompt)+len(text), m.Usage.Output, p.sess.served)

	// Hand the answer back now; wipe the conversation in the background,
	// still holding the lock, so the next request can't start until the
	// reset is confirmed.
	go func() {
		defer release()
		rctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := p.sess.reset(rctx); err != nil {
			log.Printf("claude (open): %v; replacing the process", err)
			dropKeptClaude()
			if np, e := startKeptClaude(key); e == nil {
				claudeKeep.p = np
			} else {
				log.Printf("claude (open): couldn't restart: %v", e)
			}
		}
	}()
	return m.Result, nil
}

// keptClaudeShare is how long the open Claude may take before the request
// is handed to a freshly started one: half of the time the request has left
// (15 s with the default 30 s timeout; a normal answer takes under 2 s).
func keptClaudeShare(ctx context.Context) time.Duration {
	if dl, ok := ctx.Deadline(); ok {
		return time.Until(dl) / 2
	}
	return 15 * time.Second
}

// syncKeptClaude makes the kept process match the settings: running (with
// the right model, token and frame prompt) when Cleanup or Rewrite uses
// Claude, stopped otherwise. Called at startup and whenever settings change.
// It returns at once and does the work in the background.
func syncKeptClaude(cfg Config) {
	if !keepClaudeOpenSupported {
		return
	}
	want := normalizeBackend(cfg.CleanerBackend) == backendClaude || normalizeBackend(cfg.RewriteBackend) == backendClaude
	go func() {
		claudeKeep.busy <- struct{}{}
		defer func() { <-claudeKeep.busy }()
		if !want {
			if claudeKeep.p != nil {
				log.Print("claude (open): no longer needed, stopping")
				dropKeptClaude()
			}
			return
		}
		key, err := claudeKeepKeyFor(cfg.ClaudeModel, cfg.ClaudeToken, cfg.ClaudeFramePrompt)
		if err != nil {
			log.Printf("claude (open): not started: %v", err)
			return
		}
		if claudeKeep.p != nil && claudeKeep.p.key == key {
			return
		}
		dropKeptClaude()
		if p, err := startKeptClaude(key); err == nil {
			claudeKeep.p = p
		} else {
			log.Printf("claude (open): not started: %v", err)
		}
	}()
}

// stopKeptClaude ends the kept process when LucidType quits.
func stopKeptClaude() {
	if !keepClaudeOpenSupported {
		return
	}
	select {
	case claudeKeep.busy <- struct{}{}:
		defer func() { <-claudeKeep.busy }()
	case <-time.After(3 * time.Second):
		// Something still holds it (a request in flight); stop it anyway.
	}
	if claudeKeep.p != nil {
		_ = claudeKeep.p.in.Close()
		if claudeKeep.p.cmd.Process != nil {
			_ = claudeKeep.p.cmd.Process.Kill()
		}
		claudeKeep.p = nil
		log.Print("claude (open): stopped")
	}
}

// claudeClean is the one entry point for a Claude request. On Windows it
// uses the kept process and, if that can't answer, a freshly started Claude
// on the same model. Elsewhere it always starts one per request (the kept
// process has only been run and tested on Windows so far).
func claudeClean(ctx context.Context, prompt, text, token, model, frame string) (string, error) {
	prompt = strings.TrimSpace(prompt)
	if keepClaudeOpenSupported {
		key, err := claudeKeepKeyFor(model, token, frame)
		if err != nil {
			return "", err // Claude isn't installed: the fresh start would fail the same way
		}
		out, err := keptClaudeClean(ctx, key, prompt, text)
		if err == nil {
			return out, nil
		}
		if ctx.Err() != nil {
			return "", errors.New("Claude timed out (raise the timeout in Settings)")
		}
		log.Printf("claude (open): %v; doing this request with a freshly started Claude", err)
	}
	return runClaudeCLI(ctx, prompt, text, token, model)
}
