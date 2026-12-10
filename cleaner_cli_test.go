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

func TestNormalizeBackend(t *testing.T) {
	for in, want := range map[string]string{"": "endpoint", "bogus": "endpoint", "claude": "claude",
		"codex": "codex", "copilot": "copilot", "owui": "owui", "endpoint": "endpoint"} {
		if got := normalizeBackend(in); got != want {
			t.Errorf("normalizeBackend(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOwuiAPIBase(t *testing.T) {
	cases := map[string]string{
		"":                           "",
		"box:3000":                   "http://box:3000/api",
		"https://chat.example.com/":  "https://chat.example.com/api",
		"http://10.0.0.5:8080/c/abc": "http://10.0.0.5:8080/api",
		"ws://box:3000":              "",
	}
	for in, want := range cases {
		if got := owuiAPIBase(in); got != want {
			t.Errorf("owuiAPIBase(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBackendConfigured(t *testing.T) {
	if !backendConfigured("claude", "", "", "", "") {
		t.Error("CLI backends need no fields")
	}
	if backendConfigured("endpoint", "http://x/v1", "", "", "") {
		t.Error("endpoint without a model is not configured")
	}
	if backendConfigured("owui", "", "", "box:3000", "") {
		t.Error("owui without a model is not configured")
	}
	if !backendConfigured("owui", "", "", "box:3000", "llama3") {
		t.Error("owui with address+model is configured")
	}
}

func TestClaudeEnv(t *testing.T) {
	base := []string{"PATH=C:\\x", "ANTHROPIC_API_KEY=sk", "anthropic_auth_token=t", "CLAUDE_CODE_SIMPLE=1"}
	if got := claudeEnv(base, ""); len(got) != len(base) {
		t.Error("no token: env must be unchanged")
	}
	got := strings.Join(claudeEnv(base, " tok "), "|")
	if strings.Contains(got, "ANTHROPIC") || strings.Contains(strings.ToUpper(got), "ANTHROPIC_AUTH") || strings.Contains(got, "SIMPLE") {
		t.Errorf("conflicting vars not removed: %s", got)
	}
	if !strings.Contains(got, "CLAUDE_CODE_OAUTH_TOKEN=tok") || !strings.Contains(got, "PATH=") {
		t.Errorf("token/PATH missing: %s", got)
	}
}

func TestAcpAnswerRejectsPermissions(t *testing.T) {
	m := acpMsg{Method: "session/request_permission",
		Params: json.RawMessage(`{"options":[{"optionId":"a","kind":"allow_once"},{"optionId":"r","kind":"reject_once"}]}`)}
	b, _ := json.Marshal(acpAnswer(m))
	if !strings.Contains(string(b), `"optionId":"r"`) {
		t.Errorf("expected reject option, got %s", b)
	}
	m.Params = json.RawMessage(`{"options":[{"optionId":"a","kind":"allow_once"}]}`)
	b, _ = json.Marshal(acpAnswer(m))
	if !strings.Contains(string(b), "cancelled") {
		t.Errorf("no reject option: expected cancelled, got %s", b)
	}
}

// fakeACPAgent plays the Copilot side: answers the three calls, streams two
// text chunks, and asks for a permission mid-turn (which must be rejected).
func fakeACPAgent(t *testing.T, in io.Reader, out io.Writer, gotReject chan<- bool) {
	sc := bufio.NewScanner(in)
	send := func(v any) { b, _ := json.Marshal(v); out.Write(append(b, '\n')) }
	for sc.Scan() {
		var m map[string]any
		json.Unmarshal(sc.Bytes(), &m)
		id := m["id"]
		switch m["method"] {
		case "initialize":
			send(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{}})
		case "session/new":
			send(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"sessionId": "s1"}})
		case "session/prompt":
			send(map[string]any{"jsonrpc": "2.0", "id": 99, "method": "session/request_permission",
				"params": map[string]any{"options": []any{map[string]any{"optionId": "no", "kind": "reject_once"}}}})
			for _, txt := range []string{"Hello, ", "world."} {
				send(map[string]any{"jsonrpc": "2.0", "method": "session/update",
					"params": map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk",
						"content": map[string]any{"type": "text", "text": txt}}}})
			}
			// Wait for our reply to the permission request before finishing.
			if sc.Scan() {
				gotReject <- strings.Contains(sc.Text(), `"optionId":"no"`)
			}
			send(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"stopReason": "end_turn"}})
		}
	}
}

func TestAcpConversation(t *testing.T) {
	toAgentR, toAgentW := io.Pipe()
	fromAgentR, fromAgentW := io.Pipe()
	gotReject := make(chan bool, 1)
	go fakeACPAgent(t, toAgentR, fromAgentW, gotReject)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := acpConversation(ctx, toAgentW, fromAgentR, ".", "fix this", func() string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if out != "Hello, world." {
		t.Errorf("got %q", out)
	}
	if !<-gotReject {
		t.Error("permission request was not rejected")
	}
}

func TestCliErrorDetail(t *testing.T) {
	codex := "OpenAI Codex v0.154.0\nwarning: Model metadata not found\n" +
		`ERROR: {"type":"error","status":400,"error":{"message":"The 'x' model is not supported when using Codex with a ChatGPT account.","code":"model_not_found"}}` + "\n\n"
	if got := cliErrorDetail(codex); got != "The 'x' model is not supported when using Codex with a ChatGPT account." {
		t.Errorf("codex: got %q", got)
	}
	if got := cliErrorDetail("banner\nnot logged in\n"); got != "not logged in" {
		t.Errorf("plain: got %q", got)
	}
	if got := cliErrorDetail(""); got != "" {
		t.Errorf("empty: got %q", got)
	}
}

// TestClaudeArgsIsolated pins the isolation flags: dropping any of them
// brings back the slow, chatty full-agent mode (see claudeArgs).
func TestClaudeArgsIsolated(t *testing.T) {
	want := []string{"-p", "--safe-mode", "--tools", "", "--strict-mcp-config", "--no-session-persistence"}
	if len(claudeArgs) != len(want) {
		t.Fatalf("claudeArgs = %q, want %q", claudeArgs, want)
	}
	for i := range want {
		if claudeArgs[i] != want[i] {
			t.Fatalf("claudeArgs = %q, want %q", claudeArgs, want)
		}
	}
}
