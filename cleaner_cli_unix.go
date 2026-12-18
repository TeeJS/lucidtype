//go:build darwin || linux

// cleaner_cli_darwin.go: finding and launching the AI command-line tools on
// a Mac. Same rules as Windows (see cleaner_cli.go): the tool is started
// directly by its full path, never through a shell; the text goes in on
// stdin.
//
// The Mac twist is PATH. An app started from Finder or the Dock gets a bare
// PATH (/usr/bin:/bin:/usr/sbin:/sbin): none of the folders where claude,
// codex or copilot get installed. So we also look in those folders
// ourselves, and pass them on in the tool's PATH: npm-installed tools are
// "#!/usr/bin/env node" scripts, and env needs PATH to find node.
package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// cliSearchDirs lists, in order, the folders the AI tools' installers use
// on a Mac, keeping only the ones that exist.
//
//	~/.local/bin, ~/.claude/local   Claude Code's own installer
//	/opt/homebrew/bin               Homebrew on Apple silicon (also npm -g there)
//	/usr/local/bin                  Homebrew on Intel, and many installers
//	~/.npm-global/bin               npm's "global without sudo" setup
//	~/.nvm/versions/node/<v>/bin    nvm's default Node version
func cliSearchDirs() []string {
	home, _ := os.UserHomeDir()
	var dirs []string
	if home != "" {
		dirs = append(dirs,
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".claude", "local"))
	}
	dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".npm-global", "bin"))
		if d := nvmDefaultBin(home); d != "" {
			dirs = append(dirs, d)
		}
	}
	out := dirs[:0]
	for _, d := range dirs {
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			out = append(out, d)
		}
	}
	return out
}

// nvmDefaultBin returns the bin folder of nvm's default Node version, or ""
// if nvm isn't installed. The default is whatever ~/.nvm/alias/default
// names ("22", "v22.11.0", "lts/*"…); we pick the newest installed version
// matching it, or the newest installed version if the alias can't be read.
func nvmDefaultBin(home string) string {
	versions, _ := filepath.Glob(filepath.Join(home, ".nvm", "versions", "node", "v*"))
	if len(versions) == 0 {
		return ""
	}
	sort.Slice(versions, func(i, j int) bool {
		return versionLess(filepath.Base(versions[i]), filepath.Base(versions[j]))
	})
	pick := versions[len(versions)-1]
	if b, err := os.ReadFile(filepath.Join(home, ".nvm", "alias", "default")); err == nil {
		want := strings.TrimSpace(string(b))
		if want != "" && want[0] >= '0' && want[0] <= '9' {
			want = "v" + want
		}
		for i := len(versions) - 1; i >= 0; i-- {
			v := filepath.Base(versions[i])
			if v == want || strings.HasPrefix(v, want+".") {
				pick = versions[i]
				break
			}
		}
	}
	return filepath.Join(pick, "bin")
}

// versionLess compares "v22.11.0"-style names numerically, part by part.
func versionLess(a, b string) bool {
	pa := strings.Split(strings.TrimPrefix(a, "v"), ".")
	pb := strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		na, _ := strconv.Atoi(pa[i])
		nb, _ := strconv.Atoi(pb[i])
		if na != nb {
			return na < nb
		}
	}
	return len(pa) < len(pb)
}

// findCLI returns the full path of a CLI: from PATH if it's there, else
// from the usual install folders (cliSearchDirs).
func findCLI(name string) (string, error) {
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	for _, d := range cliSearchDirs() {
		p := filepath.Join(d, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", cliMissing(fmt.Sprintf("%s isn't installed (couldn't find %q on PATH or in %s)",
		backendName(name), name, strings.Join(cliSearchDirs(), ", ")))
}

// cliWorkDir is a neutral working folder for the CLIs:
// ~/Library/Application Support/LucidType (falls back to the temp folder).
func cliWorkDir() string {
	if d := dataDir(); d != "" {
		return d
	}
	return os.TempDir()
}

// cliBaseEnv is LucidType's environment with the install folders added to
// PATH (after whatever PATH already has), so a tool's "#!/usr/bin/env node"
// line finds node.
func cliBaseEnv() []string {
	env := os.Environ()
	path := os.Getenv("PATH")
	have := map[string]bool{}
	for _, p := range filepath.SplitList(path) {
		have[p] = true
	}
	parts := []string{}
	if path != "" {
		parts = append(parts, path)
	}
	for _, d := range cliSearchDirs() {
		if !have[d] {
			parts = append(parts, d)
		}
	}
	newPath := "PATH=" + strings.Join(parts, string(os.PathListSeparator))
	for i, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			env[i] = newPath
			return env
		}
	}
	return append(env, newPath)
}

// newCLICommand builds a shell-free command for a CLI. (No window to hide on
// a Mac: a command-line tool started this way never opens Terminal.)
func newCLICommand(ctx context.Context, exe string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = cliWorkDir()
	cmd.Env = cliBaseEnv()
	cmd.WaitDelay = 2 * time.Second
	return cmd
}
