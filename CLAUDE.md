# LucidType

A Windows productivity tool with **three push-to-talk modes** sharing one tray app:

1. **Dictation** (Ctrl+\`, inherited from FreeWhisper) — hold a hotkey, speak, release; mic audio goes to a self-hosted faster-whisper server (Wyoming protocol) and the transcript is pasted at the cursor.
2. **Cleanup** (Ctrl+Shift+\`) — highlight text in any app, press the hotkey; the selection is sent to a "cleaner" (a local LLM via litellm, behind a pluggable interface) and the cleaned-up text replaces the selection **in place** (fixes grammar/spelling/punctuation, removes fillers, rejoins fragments).
3. **Rewrite** (Ctrl+Alt+\`) — same copy→LLM→paste-over flow as cleanup, but *restyles* the selection: Professional / Concise / Confident / Custom. Has its own endpoint/model (independent of cleanup) so it can use a larger model.

Both cleanup and rewrite open a **review/editing window** first (original vs. editable proposed, with a live selector row to switch styles and a Refine button) — nothing is applied without review.

LucidType is a fork/superset of **FreeWhisper** (`github.com/TeeJS/freewhisper`). The original FreeWhisper repo stays "just dictation"; LucidType keeps the dictation code and adds the cleanup mode. See `HANDOFF.md` for the origin story and `PROJECT.md` for the charter.

> **Status (2026-06-03):** Shipped to `main` — the rebrand, the charter sign-off, **cleanup mode**, **rewrite mode**, and the **review/editing window** (live style selector + Refine; gates every cleanup/rewrite before applying), plus a **dictation reliability fix** (serial transcription + silence-hallucination filter) that also went upstream to FreeWhisper (PR #8). All working and field-tested. **No open feature task.** HANDOFF.md is archived — origin story only.

## Goals
- One self-contained Windows `.exe`, no installer/runtime deps (inherited).
- **Program-agnostic cleanup** — works in Outlook, Teams, browsers, anywhere Ctrl+C/Ctrl+V work.
- Use the user's **existing** local LLM via **litellm** (OpenAI-compatible HTTP). No new GPU models (no spare VRAM); CPU/RAM are plentiful.
- **Hotkey-triggered, not live-as-you-type** (live interception needs a global keyboard hook = EDR/keylogger profile = avoided).
- Keep dictation working exactly as it does in FreeWhisper.

## Non-goals
- Live/inline grammar checking as you type.
- Cloud services (local only).
- Bundling/hosting an LLM (uses the user's existing litellm endpoint).
- Cross-platform (Windows only).

## Architecture (cleanup mode)
```
[cleanup hotkey]
   ↓
[synthetic Ctrl+C → copy selection (the selection stays highlighted)]
   ↓
[read clipboard → Cleaner.Clean(text)]
   ↓
 Phase 1: [cleaned text → clipboard → Ctrl+V replaces the still-highlighted selection]
 Phase 2: [review window: original (top) / editable proposed (bottom) / Apply]
```
The **"paste over selection" trick**: after Ctrl+C the text stays selected, so Ctrl+V of the cleaned text overwrites it in place — program-agnostic, the same reason FreeWhisper's paste works everywhere.

Reuses FreeWhisper's hardened machinery: hotkey registration, clipboard read/write (`paster.go`), modifier-neutralized Ctrl+V (and a new Ctrl+C built the same way), settings GUI (walk), config, tray, manifest, build.

## Pluggable cleaner
Define a `Cleaner` interface (text in → cleaned text [+ optional structured suggestions] out). **v1 implementation: LLM via litellm** (`POST /chat/completions`). LanguageTool (local Java HTTP server returning offset/replacement suggestions) can slot in later as a second implementation — the maintainer is *not married to one engine*.

## Conventions (inherited from FreeWhisper — keep these)
- Single `config.json` (gitignored); `config.example.json` committed. No config sprawl.
- Commit early/often; **PR-per-feature**; merge to `main`. **Branch before committing on `main`.**
- Back up before modifying (git covers tracked files with a clean tree).
- Clear, idiomatic Go; comment generously around Win32/COM — the maintainer is new to programming, so explain *why*, one concept at a time.
- Manual integration testing; unit tests where logic is pure (e.g. `vad_test.go`).

## Maintainer context
**T.J.** — experienced infrastructure/sysadmin (Windows domain, Docker, homelab, self-hosted AI stack incl. litellm) but **new to most programming**. Explain *why*, not just *what*. **Asking a question or reporting an issue is NOT approval to start coding** — it's an invitation to discuss; present options, get sign-off, then build. Three failed attempts = stop and research.

## EDR / corporate-machine reality (learned the hard way in FreeWhisper)
The work laptop runs **FortiEDR + likely clipboard DLP**. Lessons that apply *directly* to cleanup mode (which leans hard on the clipboard):
- **Clipboard restore can RACE the target's paste** on DLP machines → the *old* clipboard pastes instead of your text. FreeWhisper fixed this by making clipboard-restore opt-in (default: leave our text on the clipboard). The copy→clean→paste-over flow must be designed with this in mind.
- **Synthetic Ctrl+V/Ctrl+C must neutralize held chord modifiers** (the `sendCtrlV` atomic-batch fix) or you get Ctrl+Alt+V etc.
- Debugging mindset: the `%LOCALAPPDATA%` log tells you *which stage* failed — read it before guessing.

## Lessons learned (build sessions — read these)
- **⚠️ NEVER run raw-socket scripts via PowerShell on this machine.** A `powershell -Command` one-liner that opened a TCP socket was flagged by Windows Defender as `Trojan:Win32/ClickFix` and blocked. Use ordinary tools (e.g. `curl`/`Invoke-RestMethod` to HTTP endpoints is fine; raw `System.Net.Sockets.TcpClient` from a `-Command` string is not). When you need info from a service, prefer normal CLI tools or ask T.J. to paste output.
- **Dictation transcribes chunks SERIALLY, in order** (`startStreamingConsumer`). The original FreeWhisper design fired one parallel Wyoming connection *per chunk*; faster-whisper serves a single session per connection, so concurrent connections got crossed/dropped/timed out → dropped, duplicated, reordered text. One connection at a time, paste each as it lands. The whole `orderedPaster` reassembly layer is gone. (Fixed here and upstream.)
- **Whisper hallucinates filler on near-silent chunks** ("Thanks for watching!", a lone "you", "Pfft"). `isLikelyHallucination` (in main.go) drops a chunk when its *entire* transcript is a known stock hallucination. It's a denylist — extend it as new ones appear in the log.
- **Prompts live in DATA, never in Go code.** Cleanup's prompt + rewrite's custom prompt are config fields; the three rewrite presets live in `rewrite_prompts.json` (embedded only as shipped defaults) and in the user's `config.json`. The maintainer is firm: prompts must be editable without recompiling.
- **litellm/GLM reasoning is wasted latency for these tasks.** `glm-4.7-flash` is a reasoning model; disable "thinking" by sending `chat_template_kwargs: {"enable_thinking": false}` in the request (~6s → ~1.4s). OpenAI-style `reasoning_effort`/`thinking` params are ignored by this server. Exposed as `cleaner_enable_reasoning` / `rewrite_enable_reasoning` (default off).
- **Cleanup & rewrite share `runReviewFlow`** (copy → `sendCtrlC` → wait for clipboard *sequence number* to change → read → show the review window → on Apply, restore focus to the source window and paste-over with `sendCtrlV`). The sequence-number guard (`GetClipboardSequenceNumber`) prevents pasting stale clipboard text; single-flighted across both modes; **every failure path / Cancel bails WITHOUT pasting** so the selection is never lost. `transformText(option, text)` is the per-option LLM call the window invokes (cleanup, or a rewrite style, switchable live + Refine).
- **z-order ≠ foreground focus.** After a global hotkey the source app is still foreground, so we're a *background* process; `SetForegroundWindow` is blocked by foreground-lock, but z-order is NOT — force a window to the front with a `SetWindowPos` topmost→not-topmost toggle (`bringToFront` in paster.go), and pair it with `forceForeground` (the `AttachThreadInput` dance) for keyboard focus. Trigger it *after* the modal loop is pumping (brief delay + `Synchronize`), not before the window is shown.
- **walk's `TextEdit` (a Win32 EDIT control) only renders line breaks on `\r\n`.** A lone `\n` (e.g. from LLM output) collapses everything into one on-screen block. Normalize with `toCRLF` before `SetText`.
- **A modal dialog's message loop swallows Enter** for non-edit controls (radios/buttons), so a chord like Ctrl+Enter only reaches an `OnKeyDown` handler when the *edit box* has focus. Fix by parking focus in the edit box (`SetFocus` when a result lands) — not by attaching the handler to every control (that doesn't help).
- **Working style (reinforced the hard way):** follow explicit instructions literally; don't over-engineer beyond what's asked. When T.J. repeats a concern with frustration, STOP, re-read, and do exactly what was said.

## Build
```powershell
go build -ldflags="-H windowsgui -s -w" -o lucidtype.exe
```
`-H windowsgui` suppresses the console; `-s -w` strips symbols. The Win32 manifest is embedded via `manifest.syso`, which Go links into the `.exe` automatically. The `.syso` is baked from the human-readable source `lucidtype.exe.manifest`. **After editing that manifest, regenerate the blob:**
```powershell
rsrc -manifest lucidtype.exe.manifest -o manifest.syso
```
`rsrc` is a one-time `go install github.com/akavel/rsrc@latest` (lands in `D:\GoData\bin`). Editing the `.manifest` alone has no effect until the `.syso` is re-baked.

## Go toolchain
Go 1.26.3 lives **entirely on D:** — `D:\Go` (GOROOT, auto-detected) + `D:\GoData` (GOPATH/GOCACHE). Restart shells to pick up the PATH. (Details in HANDOFF.md.)

## Current state
Dictation, cleanup, rewrite, and the **review/editing window** all ship on `main` (LucidType PRs #1–#8; FreeWhisper #8). The review window (live style selector + Refine; original vs. editable proposed) gates every cleanup/rewrite before it's applied. **No open feature task.** `HANDOFF.md` is archived (origin story only).
