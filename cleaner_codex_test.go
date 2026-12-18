package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// argAfter returns the value following flag in args, or "".
func argAfter(args []string, flag string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}

func hasArg(args []string, want string) bool {
	for _, a := range args {
		if a == want {
			return true
		}
	}
	return false
}

func TestCodexCommandArgs(t *testing.T) {
	q := codexQuirks{unknownFeatures: map[string]bool{}}
	args := codexCommandArgs("gpt-x", `C:\Users\a b\codex-instructions.txt`, "out.txt", q)
	joined := strings.Join(args, " ")
	if args[0] != "exec" || args[1] != "-" {
		t.Fatalf("must start with exec - : %q", args)
	}
	for _, want := range []string{"--skip-git-repo-check", "--ephemeral", "--ignore-user-config"} {
		if !hasArg(args, want) {
			t.Errorf("missing %s in %q", want, args)
		}
	}
	if argAfter(args, "--sandbox") != "read-only" {
		t.Errorf("sandbox must be read-only: %q", args)
	}
	if !strings.Contains(joined, "model_reasoning_effort=low") {
		t.Errorf("effort must be low: %q", args)
	}
	// The path is a TOML string: quoted, backslashes doubled.
	if !hasArg(args, `model_instructions_file="C:\\Users\\a b\\codex-instructions.txt"`) {
		t.Errorf("instructions file not passed as a TOML string: %q", args)
	}
	if argAfter(args, "-m") != "gpt-x" {
		t.Errorf("model not passed: %q", args)
	}
	if argAfter(args, "--output-last-message") != "out.txt" {
		t.Errorf("answer file not passed: %q", args)
	}
	for _, f := range codexFeaturesOff {
		if !strings.Contains(joined, "--disable "+f) {
			t.Errorf("feature %s not switched off", f)
		}
	}
	// Switching this one off makes Codex print an error on every run.
	if strings.Contains(joined, "code_mode_host") {
		t.Error("code_mode_host must be left alone")
	}
	// With the user's config ignored, the old "no MCP servers" override is
	// not needed.
	if strings.Contains(joined, "mcp_servers") {
		t.Errorf("mcp_servers override should be gone: %q", args)
	}
}

func TestCodexCommandArgsNoModelNoInstructions(t *testing.T) {
	args := codexCommandArgs("", "", "out.txt", codexQuirks{unknownFeatures: map[string]bool{}})
	if hasArg(args, "-m") {
		t.Errorf("no model picked: -m must not be sent, so Codex uses its own default: %q", args)
	}
	if strings.Contains(strings.Join(args, " "), "model_instructions_file") {
		t.Errorf("no instructions file: the setting must not be sent: %q", args)
	}
}

func TestCodexCommandArgsQuirks(t *testing.T) {
	q := codexQuirks{noIgnoreUserConfig: true, unknownFeatures: map[string]bool{"sleep_tool": true}}
	args := codexCommandArgs("", "", "out.txt", q)
	joined := strings.Join(args, " ")
	if hasArg(args, "--ignore-user-config") {
		t.Error("an old Codex that refused --ignore-user-config must not get it again")
	}
	if !hasArg(args, "mcp_servers={}") {
		t.Error("the old way must still keep the user's MCP servers out")
	}
	if strings.Contains(joined, "--disable sleep_tool") {
		t.Error("a feature this Codex doesn't know must be left out")
	}
	if !strings.Contains(joined, "--disable plugins") {
		t.Error("the other features must still be switched off")
	}
}

func TestCodexErrorReaders(t *testing.T) {
	// Texts as Codex 0.154.0 and 0.177.4 print them (2026-12-17).
	if got := codexUnknownFeature(errors.New("Codex failed: Error: Unknown feature flag: sleep_tool")); got != "sleep_tool" {
		t.Errorf("unknown feature = %q", got)
	}
	if got := codexUnknownFeature(errors.New("Codex failed: something else")); got != "" {
		t.Errorf("unrelated error read as a feature: %q", got)
	}
	if !codexRejectsIgnoreUserConfig(errors.New("Codex failed: error: unexpected argument '--ignore-user-config' found")) {
		t.Error("old-Codex error not recognised")
	}
	if codexRejectsIgnoreUserConfig(errors.New("Codex failed: error: unexpected argument '--bogus' found")) {
		t.Error("some other argument error mistaken for --ignore-user-config")
	}

	refused := errors.New("Codex failed: The 'gpt-6.2-sol' model is not supported when using Codex with a ChatGPT account.")
	if !codexModelRefused(refused, "gpt-6.2-sol") {
		t.Error("the model-refused error must be recognised")
	}
	if codexModelRefused(refused, "") {
		t.Error("with no model sent there is nothing to fall back from")
	}
	if codexModelRefused(errors.New("Codex failed: not signed in"), "gpt-6.2-sol") {
		t.Error("an error that doesn't name the model is not a refused model")
	}
	effort := errors.New("Codex failed: Unsupported value: 'minimal' is not supported with the 'gpt-6.2-sol' model.")
	if codexModelRefused(effort, "gpt-6.2-sol") {
		t.Error("a refused effort level is not a refused model")
	}
}

func TestCodexInstructionsText(t *testing.T) {
	def := codexInstructionsText("")
	if def == "" || strings.Contains(def, "\n") {
		t.Errorf("shipped default should be one non-empty line, got %q", def)
	}
	if got := codexInstructionsText("  mine  "); got != "mine" {
		t.Errorf("config.json text should win, got %q", got)
	}
}

// fakeCodex replaces the two seams for one test: no Codex is started. run is
// called with each attempt's arguments; on success it writes "answer" to the
// answer file, as Codex does.
func fakeCodex(t *testing.T, run func(args []string) error) *[][]string {
	t.Helper()
	oldExec, oldFind, oldDir := codexExec, codexFindExe, codexWorkDir
	tmp := t.TempDir() // not LucidType's real data folder
	codexWorkDir = func() string { return tmp }
	oldQuirks, oldRefused := codexMemory.quirks, codexMemory.refused
	codexMemory.quirks = codexQuirks{unknownFeatures: map[string]bool{}}
	codexMemory.refused = map[string]time.Time{}
	t.Cleanup(func() {
		codexExec, codexFindExe, codexWorkDir = oldExec, oldFind, oldDir
		codexMemory.quirks, codexMemory.refused = oldQuirks, oldRefused
	})

	var calls [][]string
	codexFindExe = func() (string, error) { return "codex", nil }
	codexExec = func(_ context.Context, _ string, args []string, _ string) error {
		calls = append(calls, args)
		if err := run(args); err != nil {
			return err
		}
		return os.WriteFile(argAfter(args, "--output-last-message"), []byte("answer"), 0o600)
	}
	return &calls
}

func TestRunCodexRefusedModelFallsBackToDefault(t *testing.T) {
	calls := fakeCodex(t, func(args []string) error {
		if argAfter(args, "-m") == "gpt-6.2-sol" {
			return errors.New("Codex failed: The 'gpt-6.2-sol' model is not supported when using Codex with a ChatGPT account.")
		}
		return nil
	})

	out, usedDefault, err := runCodexCLI(context.Background(), "hi", "gpt-6.2-sol", "")
	if err != nil || out != "answer" || !usedDefault {
		t.Fatalf("first request: out=%q usedDefault=%v err=%v", out, usedDefault, err)
	}
	if len(*calls) != 2 || hasArg((*calls)[1], "-m") {
		t.Fatalf("want one refused try, then one with no -m; got %q", *calls)
	}

	// The refusal is remembered: the next request skips the doomed try.
	*calls = nil
	out, usedDefault, err = runCodexCLI(context.Background(), "hi", "gpt-6.2-sol", "")
	if err != nil || out != "answer" || !usedDefault {
		t.Fatalf("second request: out=%q usedDefault=%v err=%v", out, usedDefault, err)
	}
	if len(*calls) != 1 || hasArg((*calls)[0], "-m") {
		t.Fatalf("want a single try with no -m; got %q", *calls)
	}
}

func TestRunCodexAllowedModelIsUsed(t *testing.T) {
	calls := fakeCodex(t, func([]string) error { return nil })
	out, usedDefault, err := runCodexCLI(context.Background(), "hi", "gpt-6-astra", "")
	if err != nil || out != "answer" || usedDefault {
		t.Fatalf("out=%q usedDefault=%v err=%v", out, usedDefault, err)
	}
	if len(*calls) != 1 || argAfter((*calls)[0], "-m") != "gpt-6-astra" {
		t.Fatalf("want one try with the saved model; got %q", *calls)
	}
}

func TestRunCodexLearnsWhatThisCodexRefuses(t *testing.T) {
	calls := fakeCodex(t, func(args []string) error {
		joined := strings.Join(args, " ")
		switch {
		case hasArg(args, "--ignore-user-config"):
			return errors.New("Codex failed: error: unexpected argument '--ignore-user-config' found")
		case strings.Contains(joined, "--disable sleep_tool"):
			return errors.New("Codex failed: Error: Unknown feature flag: sleep_tool")
		}
		return nil
	})
	out, usedDefault, err := runCodexCLI(context.Background(), "hi", "", "")
	if err != nil || out != "answer" || usedDefault {
		t.Fatalf("out=%q usedDefault=%v err=%v", out, usedDefault, err)
	}
	if len(*calls) != 3 {
		t.Fatalf("want 3 tries (two lessons, then success), got %d", len(*calls))
	}
	// Learned for good: the next request succeeds first time.
	*calls = nil
	if _, _, err := runCodexCLI(context.Background(), "hi", "", ""); err != nil || len(*calls) != 1 {
		t.Fatalf("second request: err=%v tries=%d", err, len(*calls))
	}
}

func TestRunCodexOtherErrorsAreNotRetried(t *testing.T) {
	calls := fakeCodex(t, func([]string) error { return errors.New("Codex failed: not signed in") })
	if _, _, err := runCodexCLI(context.Background(), "hi", "gpt-6.2-sol", ""); err == nil {
		t.Fatal("want the error back")
	}
	if len(*calls) != 1 {
		t.Fatalf("an unrelated failure must not be retried; got %d tries", len(*calls))
	}
}

func TestTransformNoticeRouting(t *testing.T) {
	oldFallback := transformNoticeFallback
	t.Cleanup(func() { transformNoticeFallback = oldFallback; setTransformNoticeSink(nil) })

	var toWindow, toTray []transformNotice
	transformNoticeFallback = func(n transformNotice) { toTray = append(toTray, n) }
	n := codexDefaultModelNotice("gpt-6.2-sol", "Cleanup")
	if n.Tab != "Cleanup" || n.Button == "" || !strings.Contains(n.Text, "gpt-6.2-sol") {
		t.Fatalf("notice must name the model and lead to the Cleanup tab: %+v", n)
	}

	postTransformNotice(n) // no review window open
	setTransformNoticeSink(func(n transformNotice) { toWindow = append(toWindow, n) })
	postTransformNotice(n) // review window open
	setTransformNoticeSink(nil)
	postTransformNotice(n) // closed again

	if len(toWindow) != 1 || len(toTray) != 2 {
		t.Fatalf("window got %d, tray got %d; want 1 and 2", len(toWindow), len(toTray))
	}
}

func TestCodexConfigMustBeKept(t *testing.T) {
	// Plugins, MCP servers and coding preferences: safe to skip.
	plain := `model = "gpt-6.3-astra"
model_reasoning_effort = "high"
# model_provider = "commented-out"
[plugins."browser@openai-bundled"]
enabled = true
[mcp_servers.node_repl]
command = "node"
[projects.'d:\github\chat']
trust_level = "trusted"
`
	if codexConfigMustBeKept([]byte(plain)) {
		t.Error("a config with only plugins and preferences can be skipped")
	}
	// Anything that says where requests go, or where the sign-in lives.
	for _, line := range []string{
		`model_provider = "azure"`,
		`  profile = "work"`,
		`openai_base_url = "https://proxy.example/v1"`,
		`chatgpt_base_url = "https://x.example"`,
		`cli_auth_credentials_store = "keyring"`,
		`forced_login_method = "api"`,
		`[model_providers.azure]`,
		`[profiles.work]`,
	} {
		if !codexConfigMustBeKept([]byte(plain + line + "\n")) {
			t.Errorf("config with %q must be kept", line)
		}
	}
}
