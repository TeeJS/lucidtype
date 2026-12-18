//go:build !windows

// claude_keep_other.go: Mac and Linux don't keep a Claude open yet. The kept
// process (claude_keep.go) has only been run and tested on Windows, so here
// every request still starts its own Claude, now with the chosen model.
// To turn it on for another OS: test it there, set this to true, and give
// tieChildToUs a real body (Linux: Pdeathsig; Mac: watch the parent).
package main

import "os/exec"

const keepClaudeOpenSupported = false

func tieChildToUs(*exec.Cmd) {}
