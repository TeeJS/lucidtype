package main

// Live checks of the kept-open Claude against the REAL Claude Code on this
// PC. They cost real requests on your Claude sign-in, so they only run when
// asked for:
//
//	$env:LUCIDTYPE_LIVE_CLAUDE = "1"; go test -run ClaudeLive -v -count=1 .
//
// Optional: LUCIDTYPE_LIVE_CONFIG = path of a LucidType config.json, to use
// its saved prompts and Claude model instead of the shipped ones.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// liveTexts are twenty different dictation-like texts. Each has one word
// (its "marker") that appears in no other text, so an answer that contains
// another text's marker proves that an earlier text leaked into it.
var liveTexts = []struct{ marker, text string }{
	{"walnut", "um so I was thinking we should uh move the walnut shelf into the hallway before the weekend you know"},
	{"ferry", "the ferry leaves at like seven fifteen so we we need to be out the door by six thirty at the latest"},
	{"invoice", "can you send me the the invoice for last month I think I I never got it from accounting"},
	{"glacier", "so basically the glacier tour was cancelled because of the the weather and they are giving everybody a refund"},
	{"printer", "the printer on the second floor is jammed again um can somebody from facilities take a look at it today"},
	{"harbor", "we met down at the harbor and uh talked through the whole plan for about an hour it went pretty well"},
	{"lantern", "I left the lantern in the garage so if the the power goes out tonight thats where it is"},
	{"budget", "the budget review got moved to thursday at two so um please update your numbers before then"},
	{"orchard", "my uncle sold the orchard last spring and honestly I think he he regrets it a little bit now"},
	{"firewall", "the firewall change is scheduled for tonight at ten uh there should be no downtime but let me know"},
	{"saddle", "she bought a new saddle for the the horse and it cost way more than she was expecting to pay"},
	{"keynote", "the keynote starts at nine and uh we should get there early because the seats fill up really fast"},
	{"thermostat", "I think the thermostat in the conference room is broken its been like eighty degrees in there all week"},
	{"passport", "dont forget your passport this time um we almost missed the flight last year because of that"},
	{"gravel", "they are putting down new gravel on the driveway tomorrow so so park on the street tonight"},
	{"backup", "the backup job failed again last night I I think the disk is full can you check it this morning"},
	{"violin", "her violin recital is on saturday afternoon and uh she has been practicing every single day for it"},
	{"warranty", "the warranty on the dishwasher ran out like two weeks ago which is just perfect timing honestly"},
	{"tractor", "he spent the whole weekend fixing the tractor and um it still wont start so he is calling a mechanic"},
	{"agenda", "please send the agenda out before friday so everybody has has time to read it ahead of the meeting"},
}

func liveConfig(t *testing.T) Config {
	cfg := DefaultConfig()
	if path := os.Getenv("LUCIDTYPE_LIVE_CONFIG"); path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var saved Config
		if err := json.Unmarshal(b, &saved); err != nil {
			t.Fatal(err)
		}
		if saved.CleanerSystemPrompt != "" {
			cfg.CleanerSystemPrompt = saved.CleanerSystemPrompt
		}
		if saved.RewritePromptProfessional != "" {
			cfg.RewritePromptProfessional = saved.RewritePromptProfessional
		}
		cfg.ClaudeModel = normalizeClaudeModel(saved.ClaudeModel)
	}
	if m := os.Getenv("LUCIDTYPE_LIVE_MODEL"); m != "" {
		cfg.ClaudeModel = normalizeClaudeModel(m)
	}
	cfg.CleanerBackend = backendClaude
	return cfg
}

// processRunning reports whether a process id is still alive.
func processRunning(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	if windows.GetExitCodeProcess(h, &code) != nil {
		return false
	}
	return code == 259 // STILL_ACTIVE
}

func keptPid() int {
	claudeKeep.busy <- struct{}{}
	defer func() { <-claudeKeep.busy }()
	if claudeKeep.p == nil || claudeKeep.p.cmd.Process == nil {
		return 0
	}
	return claudeKeep.p.cmd.Process.Pid
}

func liveClean(t *testing.T, cfg Config, prompt, text string) (string, time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	start := time.Now()
	out, err := claudeClean(ctx, prompt, text, cfg.ClaudeToken, cfg.ClaudeModel, cfg.ClaudeFramePrompt)
	d := time.Since(start)
	if err != nil {
		t.Fatalf("request failed after %.2fs: %v", d.Seconds(), err)
	}
	return out, d
}

// The charter's checks that a program can make: speed over twenty different
// texts, no text carried into the next answer, a fast style change, recovery
// after the open Claude is killed, and nothing left running after quit.
func TestClaudeLive(t *testing.T) {
	if os.Getenv("LUCIDTYPE_LIVE_CLAUDE") != "1" {
		t.Skip("set LUCIDTYPE_LIVE_CLAUDE=1 to run against the real Claude")
	}
	cfg := liveConfig(t)
	t.Logf("model: %s, cleanup prompt: %d bytes", cfg.ClaudeModel, len(cfg.CleanerSystemPrompt))

	// LucidType starts the open Claude at launch; give it the few seconds a
	// person takes before their first cleanup.
	syncKeptClaude(cfg)
	time.Sleep(6 * time.Second)
	firstPid := keptPid()
	if firstPid == 0 {
		t.Fatal("the open Claude did not start")
	}

	var times []time.Duration
	for i, lt := range liveTexts {
		out, d := liveClean(t, cfg, cfg.CleanerSystemPrompt, lt.text)
		times = append(times, d)
		low := strings.ToLower(out)
		if !strings.Contains(low, lt.marker) {
			t.Errorf("text %d: its own word %q is missing from the answer: %q", i+1, lt.marker, out)
		}
		for j, other := range liveTexts {
			if j != i && strings.Contains(low, other.marker) {
				t.Errorf("text %d: the answer contains %q from text %d: %q", i+1, other.marker, j+1, out)
			}
		}
		t.Logf("%2d  %.2fs  %s", i+1, d.Seconds(), out)
	}
	if keptPid() != firstPid {
		t.Error("the open Claude was replaced during the twenty requests")
	}

	sorted := append([]time.Duration{}, times...)
	sort.Slice(sorted, func(a, b int) bool { return sorted[a] < sorted[b] })
	median := (sorted[9] + sorted[10]) / 2
	under, over5 := 0, 0
	for _, d := range times {
		if d < 2500*time.Millisecond {
			under++
		}
		if d > 5*time.Second {
			over5++
		}
	}
	t.Logf("RESULT: typical (median) %.2fs, fastest %.2fs, slowest %.2fs, %d of 20 under 2.5s, %d over 5s",
		median.Seconds(), sorted[0].Seconds(), sorted[19].Seconds(), under, over5)
	if median > time.Second || under < 18 || over5 > 0 {
		t.Errorf("slower than the charter allows (typical <= 1.0s, 18 of 20 under 2.5s, none over 5s)")
	}

	// A style change is just a different prompt with the next text.
	out, d := liveClean(t, cfg, cfg.RewritePromptProfessional, liveTexts[0].text)
	t.Logf("style change (Professional): %.2fs  %s", d.Seconds(), out)
	if d > 2500*time.Millisecond {
		t.Errorf("the style change took %.2fs", d.Seconds())
	}

	// Kill the open Claude by hand: the next cleanup must still work, and
	// the one after it must be back on a new open Claude.
	time.Sleep(time.Second) // let the reset finish
	if p, err := os.FindProcess(firstPid); err == nil {
		_ = p.Kill()
	}
	time.Sleep(500 * time.Millisecond)
	out, d = liveClean(t, cfg, cfg.CleanerSystemPrompt, liveTexts[1].text)
	t.Logf("right after the kill: %.2fs  %s", d.Seconds(), out)
	if !strings.Contains(strings.ToLower(out), liveTexts[1].marker) {
		t.Errorf("wrong answer after the kill: %q", out)
	}
	time.Sleep(6 * time.Second)
	out, d = liveClean(t, cfg, cfg.CleanerSystemPrompt, liveTexts[2].text)
	t.Logf("next one after the kill: %.2fs  %s", d.Seconds(), out)
	newPid := keptPid()
	if newPid == 0 || newPid == firstPid {
		t.Error("no new open Claude after the kill")
	}
	if d > 2500*time.Millisecond {
		t.Errorf("still slow after the kill: %.2fs", d.Seconds())
	}

	// Quit: nothing may be left running.
	time.Sleep(time.Second)
	stopKeptClaude()
	time.Sleep(time.Second)
	if processRunning(newPid) {
		t.Errorf("claude.exe (pid %d) is still running after quit", newPid)
	}
}

// A LucidType that crashes can't clean up. Windows must close the open
// Claude for it. This starts a second copy of the test program that opens a
// Claude and then dies without any cleanup.
func TestClaudeLiveCrashLeavesNothing(t *testing.T) {
	if os.Getenv("LUCIDTYPE_LIVE_CLAUDE") != "1" {
		t.Skip("set LUCIDTYPE_LIVE_CLAUDE=1 to run against the real Claude")
	}
	if os.Getenv("LUCIDTYPE_LIVE_CRASH_CHILD") == "1" {
		syncKeptClaude(liveConfig(t))
		time.Sleep(4 * time.Second)
		fmt.Printf("KEPT_PID=%d\n", keptPid())
		os.Exit(3) // no deferred calls, no stopKeptClaude: a crash
	}
	cmd := exec.Command(os.Args[0], "-test.run", "^TestClaudeLiveCrashLeavesNothing$")
	cmd.Env = append(os.Environ(), "LUCIDTYPE_LIVE_CRASH_CHILD=1")
	out, _ := cmd.Output() // exit status 3 is expected
	pid := 0
	for _, line := range strings.Split(string(out), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "KEPT_PID="); ok {
			pid, _ = strconv.Atoi(rest)
		}
	}
	if pid == 0 {
		t.Fatalf("the crashing copy did not report its Claude: %q", out)
	}
	time.Sleep(2 * time.Second)
	if processRunning(pid) {
		_ = exec.Command("taskkill", "/PID", strconv.Itoa(pid), "/T", "/F").Run()
		t.Errorf("claude.exe (pid %d) outlived the crashed LucidType", pid)
	} else {
		t.Logf("claude.exe (pid %d) was closed by Windows when its LucidType died", pid)
	}
}

// The open Claude after sitting unused (LUCIDTYPE_LIVE_IDLE_MIN minutes,
// 30 in the charter): the next cleanup must work and stay quick.
func TestClaudeLiveAfterIdle(t *testing.T) {
	mins, _ := strconv.Atoi(os.Getenv("LUCIDTYPE_LIVE_IDLE_MIN"))
	if os.Getenv("LUCIDTYPE_LIVE_CLAUDE") != "1" || mins <= 0 {
		t.Skip("set LUCIDTYPE_LIVE_CLAUDE=1 and LUCIDTYPE_LIVE_IDLE_MIN=30 to run")
	}
	cfg := liveConfig(t)
	syncKeptClaude(cfg)
	time.Sleep(6 * time.Second)
	_, d := liveClean(t, cfg, cfg.CleanerSystemPrompt, liveTexts[0].text)
	t.Logf("before the idle: %.2fs", d.Seconds())
	pid := keptPid()
	time.Sleep(time.Duration(mins) * time.Minute)
	for i := 1; i <= 3; i++ {
		out, d := liveClean(t, cfg, cfg.CleanerSystemPrompt, liveTexts[i].text)
		t.Logf("after %d idle minutes, request %d: %.2fs  %s", mins, i, d.Seconds(), out)
		if !strings.Contains(strings.ToLower(out), liveTexts[i].marker) {
			t.Errorf("wrong answer after the idle: %q", out)
		}
		if d > 5*time.Second {
			t.Errorf("request %d after the idle took %.2fs", i, d.Seconds())
		}
	}
	if keptPid() != pid {
		t.Log("note: the open Claude was replaced after the idle")
	}
	stopKeptClaude()
}
