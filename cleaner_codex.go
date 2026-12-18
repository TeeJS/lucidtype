// cleaner_codex.go: running OpenAI Codex (`codex exec`) for Cleanup and
// Rewrite. The launch rules are the ones in cleaner_cli.go: the .exe
// directly, no shell, no window, the text on stdin.
//
// Codex is a coding agent. Left alone, every request loads the user's Codex
// plugins and MCP servers and wraps a 500-token grammar fix in about 15,000
// tokens of agent instructions and tool descriptions. Measured on T.J.'s PC
// (2026-12-17, same text, 3 runs each): 7.3 s per request as LucidType 0.4.1
// ran it, about 5.2 s with the settings below, and a first run after a long
// idle took 16 s before. Most of what is left (about 2.3 s before the first
// word, even for a one-word answer) is OpenAI answering; nothing here can
// shorten that.
package main

import (
	"context"
	_ "embed"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// defaultCodexInstructions replaces Codex's own (very long) coding-agent
// instructions. It is a prompt, so it lives in a data file, not in Go code:
// codex_instructions.txt is embedded only as the shipped default, and
// "codex_instructions" in config.json overrides it without a rebuild.
//
//go:embed codex_instructions.txt
var defaultCodexInstructions string

// codexInstructionsText is the instruction text to use: the user's own from
// config.json if set, else the shipped default.
func codexInstructionsText(fromConfig string) string {
	if s := strings.TrimSpace(fromConfig); s != "" {
		return s
	}
	return strings.TrimSpace(defaultCodexInstructions)
}

// codexFeaturesOff are Codex's agent extras, switched off for our calls with
// --disable. None of them is needed to return a piece of text, and each adds
// start-up work or tool descriptions the model must read. (code_mode_host is
// left alone on purpose: switching it off makes Codex print an error on
// every run.)
var codexFeaturesOff = []string{
	"plugins", "apps", "memories", "multi_agent", "image_generation", "view_image",
	"goals", "skill_search", "tool_suggest", "browser_use", "computer_use",
	"in_app_browser", "hooks", "personality", "sleep_tool",
}

// codexQuirks is what to leave out for the installed Codex. Codex versions
// differ: a feature name may be unknown to an older or newer one (and an
// unknown name is a hard error), and an old one may not know
// --ignore-user-config. We learn each from Codex's own error, once, and stop
// sending it.
type codexQuirks struct {
	noIgnoreUserConfig bool // too old to know it, or the user's config must be kept
	unknownFeatures    map[string]bool
}

// codexConfigRoutes matches the lines of ~/.codex/config.toml that decide
// WHERE Codex sends a request or HOW it finds the sign-in: another model
// provider (a company proxy, Azure, a local server), a profile, or a
// non-default place for the credentials. A user with any of these needs
// their config, so for them we keep it (and only lose the speed-up from
// skipping it). Everyone else's config is plugins and coding preferences.
var codexConfigRoutes = regexp.MustCompile(`(?m)^[ \t]*(?:` +
	`(?:model_provider|profile|openai_base_url|chatgpt_base_url|forced_login_method|` +
	`forced_chatgpt_workspace_id|cli_auth_credentials_store)[ \t]*=` +
	`|\[(?:model_providers|profiles)[.\]])`)

// codexConfigMustBeKept reports whether a config.toml holds such a line.
// Pure, so it can be tested.
func codexConfigMustBeKept(toml []byte) bool {
	return codexConfigRoutes.Match(toml)
}

// codexUserConfigMustBeKept reads the user's Codex config (CODEX_HOME, or
// ~/.codex) and applies codexConfigMustBeKept. No file means nothing to keep.
func codexUserConfigMustBeKept() bool {
	dir := os.Getenv("CODEX_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		dir = filepath.Join(home, ".codex")
	}
	b, err := os.ReadFile(filepath.Join(dir, "config.toml"))
	return err == nil && codexConfigMustBeKept(b)
}

// codexRefusedFor is how long a refused model is remembered. While it is,
// requests skip the doomed first try (3 to 5 s) and go straight to Codex's
// default. It is forgotten after a while in case Codex was updated.
const codexRefusedFor = 10 * time.Minute

var codexMemory = struct {
	sync.Mutex
	quirks  codexQuirks
	refused map[string]time.Time // model -> when Codex refused it
}{quirks: codexQuirks{unknownFeatures: map[string]bool{}}, refused: map[string]time.Time{}}

// codexCommandArgs builds the arguments for one request. Pure, so it can be
// tested without Codex.
//
//	exec -                    read the prompt from stdin
//	--skip-git-repo-check     we don't run inside a project
//	--sandbox read-only       it may not change anything on disk
//	--ephemeral               don't save a session per request
//	--ignore-user-config      skip ~/.codex/config.toml: the user's plugins,
//	                          MCP servers, model and "xhigh" effort are for
//	                          their coding work, not for a grammar fix. The
//	                          sign-in is kept. (Not sent when that config
//	                          says where requests go: codexConfigRoutes.)
//	model_reasoning_effort    low is the lowest every model accepts
//	model_instructions_file   our one-line instructions instead of Codex's
//	--disable <feature>       see codexFeaturesOff
//	-m <model>                only when the user picked one in Settings
//	--output-last-message     the answer alone, in a file (stdout carries
//	                          progress chatter)
func codexCommandArgs(model, instructionsFile, outFile string, q codexQuirks) []string {
	args := []string{"exec", "-", "--skip-git-repo-check", "--sandbox", "read-only", "--ephemeral"}
	if q.noIgnoreUserConfig {
		// The old way: at least keep the user's MCP servers out.
		args = append(args, "-c", "mcp_servers={}")
	} else {
		args = append(args, "--ignore-user-config")
	}
	args = append(args, "-c", "model_reasoning_effort=low")
	if instructionsFile != "" {
		// The value is parsed as TOML. strconv.Quote gives a double-quoted
		// string with backslashes doubled, which is also how TOML writes a
		// Windows path.
		args = append(args, "-c", "model_instructions_file="+strconv.Quote(instructionsFile))
	}
	for _, f := range codexFeaturesOff {
		if !q.unknownFeatures[f] {
			args = append(args, "--disable", f)
		}
	}
	if model != "" {
		args = append(args, "-m", model)
	}
	return append(args, "--output-last-message", outFile)
}

// codexUnknownFeature returns the feature name from Codex's
// "Unknown feature flag: <name>" error, or "".
func codexUnknownFeature(err error) string {
	const marker = "unknown feature flag:"
	msg := err.Error()
	i := strings.Index(strings.ToLower(msg), marker)
	if i < 0 {
		return ""
	}
	fields := strings.Fields(msg[i+len(marker):])
	if len(fields) == 0 {
		return ""
	}
	return strings.Trim(fields[0], "'\"`.,")
}

// codexRejectsIgnoreUserConfig reports whether this Codex is too old to know
// --ignore-user-config ("unexpected argument '--ignore-user-config' found").
func codexRejectsIgnoreUserConfig(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "--ignore-user-config") && strings.Contains(msg, "unexpected argument")
}

// codexModelRefused reports whether err is Codex saying it may not use this
// model, e.g. "The 'gpt-6.2-sol' model is not supported when using Codex with
// a ChatGPT account." The model's name must be in the message, so some other
// "not supported" error (a bad effort level, say) isn't mistaken for it.
func codexModelRefused(err error, model string) bool {
	if model == "" {
		return false
	}
	msg := strings.ToLower(err.Error())
	if !strings.Contains(msg, strings.ToLower(model)) || strings.Contains(msg, "unsupported value") {
		return false
	}
	for _, s := range []string{"not supported", "not found", "does not exist", "not available", "do not have access"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

// writeCodexInstructions puts the instruction text in a file Codex can read
// and returns its path, or "" if that failed (Codex then uses its own
// instructions: slower, still correct). The file is rewritten only when the
// text changed.
func writeCodexInstructions(text string) string {
	if text == "" {
		return ""
	}
	path := filepath.Join(codexWorkDir(), "codex-instructions.txt")
	if old, err := os.ReadFile(path); err == nil && string(old) == text {
		return path
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		log.Printf("codex: couldn't write the instructions file: %v", err)
		return ""
	}
	return path
}

// codexExec runs Codex once and returns its error, if any. A seam: the tests
// replace it, so the retry rules below can be checked without Codex.
var codexExec = func(ctx context.Context, exe string, args []string, input string) error {
	_, err := runOnce(ctx, "Codex", newCLICommand(ctx, exe, args...), input)
	return err
}

// codexFindExe is findCLI("codex"), as a seam for the tests.
var codexFindExe = func() (string, error) { return findCLI("codex") }

// codexWorkDir is the folder for the instructions file and the answer files:
// LucidType's own data folder. A variable so the tests can use a temporary
// folder instead.
var codexWorkDir = cliWorkDir

// runCodexCLI sends input to Codex and returns its answer.
//
// usedDefault is true when the user's saved model was refused and Codex's own
// default model answered instead; the caller tells the user. Any other
// failure is an error and nothing is pasted (the Cleaner contract).
func runCodexCLI(ctx context.Context, input, model, instructions string) (answer string, usedDefault bool, err error) {
	exe, err := codexFindExe()
	if err != nil {
		return "", false, err
	}
	instructionsFile := writeCodexInstructions(instructions)
	keepUserConfig := codexUserConfigMustBeKept()
	// The answer file. Named by the clock so two requests can't share one.
	outFile := filepath.Join(codexWorkDir(), fmt.Sprintf("codex-reply-%d.txt", time.Now().UnixNano()))
	defer os.Remove(outFile)

	m := &codexMemory
	m.Lock()
	if at, ok := m.refused[model]; ok {
		if time.Since(at) < codexRefusedFor {
			model, usedDefault = "", true // refused a moment ago: don't ask again yet
		} else {
			delete(m.refused, model)
		}
	}
	m.Unlock()

	// Each pass either succeeds, learns one thing this Codex refuses and
	// tries again, or gives up. The count is a safety limit: one pass per
	// feature name, plus the two other lessons, plus the real attempt.
	for tries := 0; tries < len(codexFeaturesOff)+3; tries++ {
		m.Lock()
		q := codexQuirks{noIgnoreUserConfig: m.quirks.noIgnoreUserConfig || keepUserConfig, unknownFeatures: map[string]bool{}}
		for k := range m.quirks.unknownFeatures {
			q.unknownFeatures[k] = true
		}
		m.Unlock()

		runErr := codexExec(ctx, exe, codexCommandArgs(model, instructionsFile, outFile, q), input)
		if runErr == nil {
			b, err := os.ReadFile(outFile)
			if err != nil {
				return "", false, fmt.Errorf("Codex finished but wrote no answer: %w", err)
			}
			return string(b), usedDefault, nil
		}
		if ctx.Err() != nil {
			return "", false, runErr // out of time: don't start another try
		}
		switch f := codexUnknownFeature(runErr); {
		case f != "" && !q.unknownFeatures[f]:
			log.Printf("codex: this Codex doesn't know the feature %q; leaving it out", f)
			m.Lock()
			m.quirks.unknownFeatures[f] = true
			m.Unlock()
		case !q.noIgnoreUserConfig && codexRejectsIgnoreUserConfig(runErr):
			log.Printf("codex: this Codex doesn't know --ignore-user-config; running it the old way")
			m.Lock()
			m.quirks.noIgnoreUserConfig = true
			m.Unlock()
		case codexModelRefused(runErr, model):
			log.Printf("codex: model %q refused (%v); using Codex's own default", model, runErr)
			m.Lock()
			m.refused[model] = time.Now()
			m.Unlock()
			model, usedDefault = "", true
		default:
			return "", false, runErr
		}
	}
	return "", false, fmt.Errorf("Codex kept refusing its own options; update Codex and try again")
}
