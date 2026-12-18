package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// codexLiveText is a dictated-style sample, about the size of a real request.
const codexLiveText = "so um i was thinking about the the meeting we had on tuesday and i think " +
	"we should of sent the notes out sooner because like half the team didnt know what was decided " +
	"and uh now their asking me about the the timeline again so can you send a quick summary to " +
	"everyone and also remind them that the the deadline for the draft is friday not monday " +
	"and if anyone has questions they should ask me or sarah before thursday"

// TestCodexSpeedLive times real Codex requests: three the way LucidType
// 0.4.1 ran Codex and three the way it runs now, same model and text.
// Skipped unless LUCIDTYPE_LIVE_CODEX=1 (it uses the signed-in account).
//
//	LUCIDTYPE_LIVE_CODEX_MODEL   model for both sets ("" = Codex's default)
//	LUCIDTYPE_LIVE_CODEX_SAVED   also run once with this saved model, to see
//	                             the refused-model fallback work for real
func TestCodexSpeedLive(t *testing.T) {
	if os.Getenv("LUCIDTYPE_LIVE_CODEX") != "1" {
		t.Skip("set LUCIDTYPE_LIVE_CODEX=1 to time the real Codex")
	}
	exe, err := findCLI("codex")
	if err != nil {
		t.Fatal(err)
	}
	model := os.Getenv("LUCIDTYPE_LIVE_CODEX_MODEL")
	input := strings.TrimSpace(defaultCleanerSystemPrompt) + "\n\nText:\n" + codexLiveText
	t.Logf("codex: %s, model %q, %d characters in", exe, model, len(input))

	// The 0.4.1 way, kept in this file so the comparison outlives the old code.
	oldRun := func(ctx context.Context) (string, error) { return codexOldArgsRun(ctx, exe, model, input) }
	newRun := func(ctx context.Context) (string, error) {
		out, _, err := runCodexCLI(ctx, input, model, codexInstructionsText(""))
		return out, err
	}

	one := func(label string, run func(context.Context) (string, error)) float64 {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		start := time.Now()
		out, err := run(ctx)
		secs := time.Since(start).Seconds()
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		if strings.TrimSpace(out) == "" {
			t.Fatalf("%s: empty answer", label)
		}
		t.Logf("%s: %.2f s  %q", label, secs, out)
		return secs
	}

	// The very first request is timed on its own: after Codex has sat idle
	// it is slower, whatever the arguments.
	one("first request (new)", newRun)
	// Then three of each, taking turns, so a slow or fast minute at OpenAI
	// hits both the same.
	var oldSum, newSum float64
	for i := 1; i <= 3; i++ {
		oldSum += one(fmt.Sprintf("old run %d", i), oldRun)
		newSum += one(fmt.Sprintf("new run %d", i), newRun)
	}
	t.Logf("average of 3: old %.2f s, new %.2f s, saved %.2f s", oldSum/3, newSum/3, (oldSum-newSum)/3)

	if saved := os.Getenv("LUCIDTYPE_LIVE_CODEX_SAVED"); saved != "" {
		for i := 1; i <= 2; i++ {
			ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
			start := time.Now()
			out, usedDefault, err := runCodexCLI(ctx, input, saved, codexInstructionsText(""))
			cancel()
			t.Logf("saved model %q, request %d: %.2f s, used Codex's default=%v, err=%v  %q",
				saved, i, time.Since(start).Seconds(), usedDefault, err, out)
			if err != nil {
				t.Fatal(err)
			}
		}
	}

	// The model list, asked of the same Codex.
	ctx, cancel := context.WithTimeout(context.Background(), codexModelsTimeout)
	defer cancel()
	start := time.Now()
	models, err := fetchCodexModels(ctx)
	t.Logf("model list: %.2f s, %q, err=%v", time.Since(start).Seconds(), models, err)
}

// codexOldArgsRun runs Codex the way LucidType 0.4.1 did, for comparisons.
func codexOldArgsRun(ctx context.Context, exe, model, input string) (string, error) {
	outFile := filepath.Join(cliWorkDir(), fmt.Sprintf("codex-reply-old-%d.txt", time.Now().UnixNano()))
	defer os.Remove(outFile)
	args := []string{"exec", "-", "--skip-git-repo-check", "--sandbox", "read-only",
		"--ephemeral", "-c", "mcp_servers={}", "-c", "model_reasoning_effort=low"}
	if model != "" {
		args = append(args, "-m", model)
	}
	args = append(args, "--output-last-message", outFile)
	if _, err := runOnce(ctx, "Codex", newCLICommand(ctx, exe, args...), input); err != nil {
		return "", err
	}
	b, err := os.ReadFile(outFile)
	return string(b), err
}

// TestCodexAccuracyLive sends the same texts through the old and the new way
// of running Codex and writes every answer to a file, so they can be graded
// side by side (the speed-up must not cost accuracy). Skipped unless
// LUCIDTYPE_LIVE_CODEX=1 and both files are named:
//
//	LUCIDTYPE_LIVE_CODEX_SET   JSON in:  {"texts": [...], "prompts": {"cleanup": "...", ...}}
//	LUCIDTYPE_LIVE_CODEX_OUT   JSON out: one row per answer
//	LUCIDTYPE_LIVE_CODEX_MODEL model for both ways ("" = Codex's default)
func TestCodexAccuracyLive(t *testing.T) {
	setPath, outPath := os.Getenv("LUCIDTYPE_LIVE_CODEX_SET"), os.Getenv("LUCIDTYPE_LIVE_CODEX_OUT")
	if os.Getenv("LUCIDTYPE_LIVE_CODEX") != "1" || setPath == "" || outPath == "" {
		t.Skip("set LUCIDTYPE_LIVE_CODEX=1, LUCIDTYPE_LIVE_CODEX_SET and LUCIDTYPE_LIVE_CODEX_OUT")
	}
	exe, err := findCLI("codex")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(setPath)
	if err != nil {
		t.Fatal(err)
	}
	var set struct {
		Texts   []string          `json:"texts"`
		Prompts map[string]string `json:"prompts"`
	}
	if err := json.Unmarshal(raw, &set); err != nil {
		t.Fatal(err)
	}
	model := os.Getenv("LUCIDTYPE_LIVE_CODEX_MODEL")

	type row struct {
		Way    string  `json:"way"` // "old" or "new"
		Prompt string  `json:"prompt"`
		Text   int     `json:"text"`
		Secs   float64 `json:"secs"`
		Result string  `json:"result"`
		Error  string  `json:"error,omitempty"`
	}
	var rows []row
	for name, prompt := range set.Prompts {
		for i, text := range set.Texts {
			// Exactly what CLICleaner.Clean sends to Codex.
			input := strings.TrimSpace(prompt) + "\n\nText:\n" + text
			// The two ways run side by side: same minute, same load at OpenAI.
			res := make(chan row, 2)
			for _, way := range []string{"old", "new"} {
				go func(way string) {
					ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
					defer cancel()
					start := time.Now()
					var out string
					var err error
					if way == "old" {
						out, err = codexOldArgsRun(ctx, exe, model, input)
					} else {
						out, _, err = runCodexCLI(ctx, input, model, codexInstructionsText(""))
					}
					r := row{Way: way, Prompt: name, Text: i, Secs: time.Since(start).Seconds(), Result: strings.TrimSpace(out)}
					if err != nil {
						r.Error = err.Error()
					}
					res <- r
				}(way)
			}
			a, b := <-res, <-res
			rows = append(rows, a, b)
			t.Logf("%s text %d: %s %.1f s, %s %.1f s", name, i, a.Way, a.Secs, b.Way, b.Secs)
		}
	}
	out, _ := json.MarshalIndent(map[string]any{"texts": set.Texts, "prompts": set.Prompts, "model": model, "rows": rows}, "", " ")
	if err := os.WriteFile(outPath, out, 0o600); err != nil {
		t.Fatal(err)
	}
}
