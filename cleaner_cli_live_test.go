package main

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestCLIBackendsLive runs a real cleanup through each installed CLI.
// Skipped unless LUCIDTYPE_LIVE_CLI=1 (it uses the signed-in accounts).
func TestCLIBackendsLive(t *testing.T) {
	if os.Getenv("LUCIDTYPE_LIVE_CLI") != "1" {
		t.Skip("set LUCIDTYPE_LIVE_CLI=1 to run against the real CLIs")
	}
	for _, b := range []string{backendClaude, backendCodex, backendCopilot} {
		t.Run(b, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
			defer cancel()
			start := time.Now()
			c := &CLICleaner{Backend: b, SystemPrompt: defaultCleanerSystemPrompt}
			out, err := c.Clean(ctx, "um so i think we should of went to the the meeting yesterday")
			t.Logf("%s: %.1fs %q err=%v", b, time.Since(start).Seconds(), out, err)
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
