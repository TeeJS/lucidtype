//go:build windows

package main

// cliSetupSteps: Windows wording (PowerShell). ok=false for AIs without steps.
func cliSetupSteps(backend string) (cliSetup, bool) {
	open := cliStep{Text: "1. Click Start, type PowerShell, and press Enter."}
	paste := func(cmd string) cliStep {
		return cliStep{Text: "2. Click Copy, then right-click inside PowerShell to paste, and press Enter:", Copy: cmd}
	}
	switch backend {
	case backendClaude:
		return cliSetup{Lead: "Uses your Claude Pro or Max plan. No API key needed.", Tool: "Claude Code", Steps: []cliStep{
			open,
			paste("irm https://claude.ai/install.ps1 | iex"),
			{Text: "3. When it finishes, close PowerShell. Open it again the same way, type  claude  and press Enter."},
			{Text: "4. A browser window opens. Sign in with your Claude account, then close PowerShell."},
		}}, true
	case backendCodex:
		return cliSetup{Lead: "Uses your ChatGPT plan. No API key needed.", Tool: "Codex", Steps: []cliStep{
			open,
			paste(`powershell -ExecutionPolicy ByPass -c "irm https://chatgpt.com/codex/install.ps1 | iex"`),
			{Text: "3. When it finishes, close PowerShell. Open it again, type  codex  and press Enter."},
			{Text: "4. Choose 'Sign in with ChatGPT' and sign in in the browser, then close PowerShell."},
		}}, true
	case backendCopilot:
		return cliSetup{Lead: "Uses your GitHub Copilot plan. No API key needed.", Tool: "the Copilot CLI", Steps: []cliStep{
			open,
			paste("winget install GitHub.Copilot"),
			{Text: "3. When it finishes, close PowerShell. Open it again, type  copilot  and press Enter."},
			{Text: "4. Type  /login  and press Enter, sign in in the browser, then close PowerShell."},
		}}, true
	}
	return cliSetup{}, false
}
