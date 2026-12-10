//go:build windows

// cleaner_cli_windows.go: finding and launching the AI command-line tools on
// Windows. The rules (see cleaner_cli.go): launch the .exe directly, never
// through cmd.exe or PowerShell; no console window; stdin for the text.
package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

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

// cliBaseEnv is the environment a CLI starts with: LucidType's own.
func cliBaseEnv() []string { return os.Environ() }
