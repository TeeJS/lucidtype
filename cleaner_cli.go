// cleaner_cli.go: the "subscription" AI backends for Cleanup and Rewrite,
// ported from Bedrock Panel's lucidtypeAI.js.
//
// Besides an OpenAI-compatible endpoint (cleaner_llm.go), LucidType can hand
// the text to an AI the user already pays for, through that vendor's own
// command-line tool:
//
//	claude   — Claude Code (`claude -p`), i.e. a Claude Pro/Max subscription
//	codex    — OpenAI Codex (`codex exec`), i.e. a ChatGPT subscription
//	copilot  — GitHub Copilot CLI (`copilot --acp`), a Copilot subscription
//	owui     — Open WebUI (HTTP, no CLI)
//
// How the CLIs are run, and why (EDR — see CLAUDE.md):
//   - Each is launched DIRECTLY by its .exe path — never through cmd.exe or
//     PowerShell. Codex installs via npm as a .cmd shim, so we follow the
//     shim to the native codex.exe it wraps.
//   - CREATE_NO_WINDOW: no console flashes up.
//   - The text goes in on stdin, never on the command line.
//   - The working directory is LucidType's own data folder, so the CLI
//     doesn't pick up some project's instructions from wherever LucidType
//     happened to start.
//   - A timeout kills the process; every failure returns an error, so the
//     review window shows it and nothing is pasted (the Cleaner contract).
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Backend IDs as stored in config.json.
const (
	backendEndpoint = "endpoint"
	backendClaude   = "claude"
	backendCodex    = "codex"
	backendCopilot  = "copilot"
	backendOWUI     = "owui"
)

// backendChoices is the order (and wording) of the AI picker in Settings.
// The labels name the subscription people recognize, then the tool used.
var backendChoices = []struct{ ID, Label string }{
	{backendEndpoint, "OpenAI-compatible endpoint (litellm, Ollama, OpenAI API…)"},
	{backendClaude, "Claude subscription (via Claude Code)"},
	{backendCodex, "ChatGPT subscription (via Codex CLI)"},
	{backendCopilot, "GitHub Copilot subscription (via Copilot CLI)"},
	{backendOWUI, "Open WebUI"},
}

// normalizeBackend maps anything unknown or empty to the endpoint default.
func normalizeBackend(b string) string {
	switch b {
	case backendClaude, backendCodex, backendCopilot, backendOWUI:
		return b
	}
	return backendEndpoint
}

// CLICleaner implements Cleaner by running a vendor CLI once per request.
type CLICleaner struct {
	Backend      string // backendClaude / backendCodex / backendCopilot
	SystemPrompt string
	ClaudeToken  string // optional `claude setup-token` value (Claude only)
	CodexModel   string // Codex only; "" = first model the account allows
}

// Clean sends the prompt + text to the CLI and returns its answer.
func (c *CLICleaner) Clean(ctx context.Context, text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", errors.New("nothing to transform")
	}
	// CLI agents take one combined prompt (no system/user split) — same
	// wording as Bedrock.
	input := strings.TrimSpace(c.SystemPrompt) + "\n\nText:\n" + text
	var out string
	var err error
	switch c.Backend {
	case backendClaude:
		// Claude gets the prompt as its real system prompt and ONLY the text on
		// stdin. Measured: more reliable (the combined form sometimes came back
		// unchanged) and slightly faster than the combined input.
		out, err = runClaudeCLI(ctx, strings.TrimSpace(c.SystemPrompt), text, c.ClaudeToken)
	case backendCodex:
		out, err = runCodexCLI(ctx, input, c.CodexModel)
	case backendCopilot:
		out, err = runCopilotACP(ctx, input)
	default:
		return "", fmt.Errorf("unknown AI backend %q", c.Backend)
	}
	if err != nil {
		return "", err
	}
	out = strings.TrimSpace(out)
	if out == "" {
		return "", fmt.Errorf("%s returned no text", backendName(c.Backend))
	}
	return out, nil
}

func backendName(b string) string {
	switch b {
	case backendClaude:
		return "Claude"
	case backendCodex:
		return "Codex"
	case backendCopilot:
		return "Copilot"
	case backendOWUI:
		return "Open WebUI"
	}
	return "The endpoint"
}

// ---- finding the executables ----

// findCLI returns the full path of a CLI on PATH (honoring PATHEXT), with an
// npm .cmd shim resolved to the native .exe it wraps when one exists.
func findCLI(name string) (string, error) {
	p, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("%s isn't installed (couldn't find %q on PATH)", backendName(name), name)
	}
	if strings.EqualFold(filepath.Ext(p), ".cmd") {
		if native := nativeFromNpmShim(name, filepath.Dir(p)); native != "" {
			return native, nil
		}
		// A .cmd shim needs cmd.exe to run, and we never spawn a shell (EDR).
		return "", fmt.Errorf("%s is installed through npm, which LucidType can't start without a shell. "+
			"Install the standalone version instead (see the note under Settings -> AI)", backendName(name))
	}
	return p, nil
}

// nativeFromNpmShim finds the platform binary an npm-installed CLI ships
// inside node_modules (Codex: @openai/codex-win32-x64/.../codex.exe).
func nativeFromNpmShim(name, npmDir string) string {
	if name != "codex" {
		return ""
	}
	pattern := filepath.Join(npmDir, "node_modules", "@openai", "codex", "node_modules",
		"@openai", "codex-win32-*", "vendor", "*", "bin", "codex.exe")
	matches, _ := filepath.Glob(pattern)
	if len(matches) > 0 {
		return matches[0]
	}
	return ""
}

// cliWorkDir is a neutral working directory for the CLIs: %LOCALAPPDATA%\lucidtype.
func cliWorkDir() string {
	dir := filepath.Join(os.Getenv("LOCALAPPDATA"), "lucidtype")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

const createNoWindow = 0x08000000

// newCLICommand builds a hidden, shell-free command for a CLI.
func newCLICommand(ctx context.Context, exe string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = cliWorkDir()
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

// runOnce runs cmd with input on stdin and returns stdout. A non-zero exit
// surfaces the CLI's own message (many print errors to stdout, not stderr).
func runOnce(ctx context.Context, who string, cmd *exec.Cmd, input string) (string, error) {
	var stdout, stderr bytes.Buffer
	cmd.Stdin = strings.NewReader(input)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return "", fmt.Errorf("%s timed out (raise the timeout in Settings)", who)
	}
	if err != nil {
		detail := cliErrorDetail(stderr.String() + "\n" + stdout.String())
		if detail == "" {
			detail = err.Error()
		}
		return "", fmt.Errorf("%s failed: %s", who, detail)
	}
	return stdout.String(), nil
}

// cliErrorDetail picks the line that explains a CLI failure. CLIs print a
// lot of noise (banners, warnings) before the real error, so prefer the LAST
// line mentioning an error, and pull out a JSON "message" field if it has
// one (Codex prints API errors as JSON).
func cliErrorDetail(output string) string {
	lines := strings.Split(strings.ReplaceAll(output, "\r", ""), "\n")
	pick := ""
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" {
			continue
		}
		if pick == "" {
			pick = l // fallback: the last non-empty line
		}
		if strings.Contains(strings.ToLower(l), "error") {
			pick = l
			break
		}
	}
	if i := strings.Index(pick, `"message":"`); i >= 0 {
		rest := pick[i+len(`"message":"`):]
		if j := strings.Index(rest, `"`); j >= 0 {
			pick = rest[:j]
		}
	}
	if len(pick) > 400 {
		pick = pick[:400]
	}
	return pick
}

// ---- Claude ----

// claudeEnv is the environment for `claude`. With a token set, it's passed
// as CLAUDE_CODE_OAUTH_TOKEN and the variables that would outrank it (an API
// key, an auth token, bare mode) are removed — same rule as Bedrock's
// claudeAuth.js. Without one, Claude Code uses its own saved sign-in.
func claudeEnv(base []string, token string) []string {
	token = strings.TrimSpace(token)
	if token == "" {
		return base
	}
	drop := map[string]bool{"ANTHROPIC_API_KEY": true, "ANTHROPIC_AUTH_TOKEN": true,
		"CLAUDE_CODE_SIMPLE": true, "CLAUDE_CODE_OAUTH_TOKEN": true}
	out := make([]string, 0, len(base)+1)
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if !drop[strings.ToUpper(k)] {
			out = append(out, kv)
		}
	}
	return append(out, "CLAUDE_CODE_OAUTH_TOKEN="+token)
}

// claudeArgs runs Claude Code as a plain text-in/text-out model call, NOT as
// the user's full coding agent. Without these flags `claude -p` loads the
// user's CLAUDE.md, skills, hooks, every MCP server and every tool on each
// call. That made cleanup ~3x slower (7.2 s vs 2.6 s measured) and let the
// agent's habits leak commentary into the result.
//   --safe-mode               skip CLAUDE.md, skills, plugins, hooks, MCP
//   --tools ""                no built-in tools (it only needs to answer)
//   --strict-mcp-config       with no --mcp-config: zero MCP servers
//   --no-session-persistence  don't save a session per cleanup
// runClaudeCLI adds --system-prompt <the cleanup/rewrite prompt>, which
// REPLACES Claude Code's own agent prompt (the part that makes it chatty).
// (Not --bare: that also skips the saved sign-in.) Same set Bedrock Panel
// uses for unattended analysis.
var claudeArgs = []string{"-p", "--safe-mode", "--tools", "", "--strict-mcp-config", "--no-session-persistence"}

func runClaudeCLI(ctx context.Context, systemPrompt, text, token string) (string, error) {
	exe, err := findCLI("claude")
	if err != nil {
		return "", err
	}
	args := append(append([]string{}, claudeArgs...), "--system-prompt", systemPrompt)
	cmd := newCLICommand(ctx, exe, args...)
	cmd.Env = claudeEnv(os.Environ(), token)
	return runOnce(ctx, "Claude", cmd, text)
}

// ---- Codex ----

// codexArgs runs Codex as a plain text-in/text-out call, the same idea as
// claudeArgs: a read-only sandbox, no saved session, no MCP servers, and
// low reasoning effort (the user's own config may say "xhigh", which is
// far too slow for a grammar fix). Measured 2026-12-09: ~7 s, answer only.
var codexArgs = []string{"exec", "-", "--skip-git-repo-check", "--sandbox", "read-only",
	"--ephemeral", "-c", "mcp_servers={}", "-c", "model_reasoning_effort=low"}

func runCodexCLI(ctx context.Context, input, model string) (string, error) {
	exe, err := findCLI("codex")
	if err != nil {
		return "", err
	}
	// Codex prints progress to stdout; --output-last-message writes just the
	// final answer to a file, which is what we want.
	outFile := filepath.Join(cliWorkDir(), fmt.Sprintf("codex-reply-%d.txt", time.Now().UnixNano()))
	defer os.Remove(outFile)
	if model == "" {
		model = defaultCodexModel()
	}
	args := append([]string{}, codexArgs...)
	if model != "" {
		// Override the model in the user's ~/.codex/config.toml, which may
		// name one their ChatGPT sign-in isn't allowed to use.
		args = append(args, "-m", model)
	}
	args = append(args, "--output-last-message", outFile)
	cmd := newCLICommand(ctx, exe, args...)
	if _, err := runOnce(ctx, "Codex", cmd, input); err != nil {
		return "", err
	}
	b, err := os.ReadFile(outFile)
	if err != nil {
		return "", fmt.Errorf("Codex finished but wrote no answer: %w", err)
	}
	return string(b), nil
}

// ---- Copilot (ACP: JSON-RPC over stdin/stdout, one JSON object per line) ----

type acpMsg struct {
	ID     *json.RawMessage `json:"id,omitempty"`
	Method string           `json:"method,omitempty"`
	Params json.RawMessage  `json:"params,omitempty"`
	Result json.RawMessage  `json:"result,omitempty"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func runCopilotACP(ctx context.Context, input string) (string, error) {
	exe, err := findCLI("copilot")
	if err != nil {
		return "", err
	}
	cmd := newCLICommand(ctx, exe, "--acp")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("Copilot didn't start: %w", err)
	}
	defer func() {
		stdin.Close()
		if cmd.Process != nil {
			cmd.Process.Kill()
		}
		cmd.Wait()
	}()
	return acpConversation(ctx, stdin, stdout, cliWorkDir(), input, func() string { return stderr.String() })
}

// acpConversation drives one prompt over an ACP connection: initialize →
// session/new → session/prompt, collecting the agent's text. It never grants
// a tool permission: this is text-in, text-out only. Split from
// runCopilotACP so it can be tested against a fake agent.
func acpConversation(ctx context.Context, w io.Writer, r io.Reader, cwd, input string, stderr func() string) (string, error) {
	var mu sync.Mutex
	write := func(v any) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		mu.Lock()
		defer mu.Unlock()
		_, err = w.Write(append(b, '\n'))
		return err
	}

	type reply struct {
		result json.RawMessage
		err    error
	}
	pending := map[int]chan reply{}
	var pmu sync.Mutex
	nextID := 0
	call := func(method string, params any) (json.RawMessage, error) {
		pmu.Lock()
		nextID++
		id := nextID
		ch := make(chan reply, 1)
		pending[id] = ch
		pmu.Unlock()
		if err := write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
			return nil, err
		}
		select {
		case rep := <-ch:
			return rep.result, rep.err
		case <-ctx.Done():
			return nil, errors.New("Copilot timed out (raise the timeout in Settings)")
		}
	}

	var textMu sync.Mutex
	var text strings.Builder
	readerDone := make(chan error, 1)
	go func() {
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
		for sc.Scan() {
			var m acpMsg
			if json.Unmarshal(sc.Bytes(), &m) != nil {
				continue
			}
			switch {
			case m.ID != nil && m.Method == "": // a response to one of our calls
				var id int
				if json.Unmarshal(*m.ID, &id) != nil {
					continue
				}
				pmu.Lock()
				ch := pending[id]
				delete(pending, id)
				pmu.Unlock()
				if ch != nil {
					if m.Error != nil {
						ch <- reply{err: fmt.Errorf("Copilot: %s", m.Error.Message)}
					} else {
						ch <- reply{result: m.Result}
					}
				}
			case m.ID != nil: // the agent is asking US something
				// Reply off the reader goroutine: if the agent is busy
				// writing to us, a blocking write here would deadlock.
				go write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": acpAnswer(m)})
			case m.Method == "session/update":
				var p struct {
					Update struct {
						SessionUpdate string `json:"sessionUpdate"`
						Content       struct {
							Type string `json:"type"`
							Text string `json:"text"`
						} `json:"content"`
					} `json:"update"`
				}
				if json.Unmarshal(m.Params, &p) == nil && p.Update.SessionUpdate == "agent_message_chunk" && p.Update.Content.Type == "text" {
					textMu.Lock()
					text.WriteString(p.Update.Content.Text)
					textMu.Unlock()
				}
			}
		}
		readerDone <- sc.Err()
		// Fail every call still waiting: the agent went away.
		pmu.Lock()
		for id, ch := range pending {
			detail := strings.TrimSpace(stderr())
			if len(detail) > 400 {
				detail = detail[:400]
			}
			ch <- reply{err: fmt.Errorf("Copilot exited early %s", detail)}
			delete(pending, id)
		}
		pmu.Unlock()
	}()

	if _, err := call("initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{"fs": map[string]bool{"readTextFile": false, "writeTextFile": false}, "terminal": false},
	}); err != nil {
		return "", err
	}
	res, err := call("session/new", map[string]any{"cwd": cwd, "mcpServers": []any{}})
	if err != nil {
		return "", err
	}
	var sess struct {
		SessionID string `json:"sessionId"`
	}
	if json.Unmarshal(res, &sess) != nil || sess.SessionID == "" {
		return "", errors.New("Copilot didn't start a session")
	}
	res, err = call("session/prompt", map[string]any{
		"sessionId": sess.SessionID,
		"prompt":    []any{map[string]string{"type": "text", "text": input}},
	})
	if err != nil {
		return "", err
	}
	var done struct {
		StopReason string `json:"stopReason"`
	}
	json.Unmarshal(res, &done)
	if done.StopReason == "refusal" {
		return "", errors.New("Copilot refused the request")
	}
	textMu.Lock()
	defer textMu.Unlock()
	return text.String(), nil
}

// acpAnswer is our reply to a request from the agent. Permission requests
// are always rejected (fail closed); anything else gets an empty result.
func acpAnswer(m acpMsg) any {
	if m.Method != "session/request_permission" {
		return map[string]any{}
	}
	var p struct {
		Options []struct {
			OptionID string `json:"optionId"`
			Kind     string `json:"kind"`
		} `json:"options"`
	}
	json.Unmarshal(m.Params, &p)
	for _, want := range []string{"reject_once", "reject_always"} {
		for _, o := range p.Options {
			if o.Kind == want {
				return map[string]any{"outcome": map[string]string{"outcome": "selected", "optionId": o.OptionID}}
			}
		}
	}
	return map[string]any{"outcome": map[string]string{"outcome": "cancelled"}}
}

// ---- Open WebUI ----

// owuiAPIBase turns whatever the user typed ("box:3000", "https://chat.x/")
// into the base the OpenAI-style client appends /chat/completions to:
// <origin>/api. Mirrors Bedrock's normalizeOwuiUrl. "" means unusable.
func owuiAPIBase(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		if i := strings.Index(s, "://"); i >= 0 {
			return "" // ws://, ftp:// etc. aren't a web UI
		}
		s = "http://" + strings.TrimLeft(s, "/")
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host + "/api"
}
