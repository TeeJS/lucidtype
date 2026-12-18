package main

import (
	"context"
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

	// The 0.4.1 way, copied here so the comparison outlives the old code.
	oldRun := func(ctx context.Context) (string, error) {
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
