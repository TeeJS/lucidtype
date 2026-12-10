//go:build darwin

package main

// cliSetupSteps: Mac wording (Terminal). The same four steps as Windows
// (cli_setup_windows.go); every command is the vendor's own curl-to-shell
// installer, so nothing (Node, Homebrew) has to be installed first. URLs
// checked live 2026-12-09: claude.ai/install.sh, chatgpt.com/codex/install.sh,
// gh.io/copilot-install (GitHub's script; installs to ~/.local/bin, which
// findCLI searches). ok=false for AIs without steps.
func cliSetupSteps(backend string) (cliSetup, bool) {
	open := cliStep{Text: "1. Press ⌘ Space, type Terminal, and press Return."}
	paste := func(cmd string) cliStep {
		return cliStep{Text: "2. Click Copy, then click inside Terminal, press ⌘V, and press Return:", Copy: cmd}
	}
	switch backend {
	case backendClaude:
		return cliSetup{Lead: "Uses your Claude Pro or Max plan. No API key needed.", Tool: "Claude Code", Steps: []cliStep{
			open,
			paste("curl -fsSL https://claude.ai/install.sh | bash"),
			{Text: "3. When it finishes, close Terminal. Open it again the same way, type  claude  and press Return."},
			{Text: "4. A browser window opens. Sign in with your Claude account, then close Terminal."},
		}}, true
	case backendCodex:
		return cliSetup{Lead: "Uses your ChatGPT plan. No API key needed.", Tool: "Codex", Steps: []cliStep{
			open,
			paste("curl -fsSL https://chatgpt.com/codex/install.sh | sh"),
			{Text: "3. When it finishes, close Terminal. Open it again, type  codex  and press Return."},
			{Text: "4. Choose 'Sign in with ChatGPT' and sign in in the browser, then close Terminal."},
		}}, true
	case backendCopilot:
		return cliSetup{Lead: "Uses your GitHub Copilot plan. No API key needed.", Tool: "the Copilot CLI", Steps: []cliStep{
			open,
			paste("curl -fsSL https://gh.io/copilot-install | bash"),
			{Text: "3. When it finishes, close Terminal. Open it again, type  copilot  and press Return."},
			{Text: "4. Type  /login  and press Return, sign in in the browser, then close Terminal."},
		}}, true
	}
	return cliSetup{}, false
}
