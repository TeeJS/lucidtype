# LucidType

A Windows productivity tool with **two push-to-talk modes** sharing one tray app:

1. **Dictation** (inherited from FreeWhisper) — hold a hotkey, speak, release; mic audio goes to a self-hosted faster-whisper server (Wyoming protocol) and the transcript is pasted at the cursor.
2. **Cleanup** (the new capability) — highlight text in any app, press a *second* hotkey; the selection is sent to a "cleaner" (a local LLM via litellm, behind a pluggable interface) and the cleaned-up text replaces the selection **in place**. A later phase adds a review window (original vs. editable proposed).

LucidType is a fork/superset of **FreeWhisper** (`github.com/TeeJS/freewhisper`). The original FreeWhisper repo stays "just dictation"; LucidType keeps the dictation code and adds the cleanup mode. See `HANDOFF.md` for the origin story and `PROJECT.md` for the charter.

> **Status note:** this repo was seeded from FreeWhisper's full code + history. Phase 0 (the `freewhisper` → `lucidtype` rebrand) is **done**: module path, binary name, log dir (`%LOCALAPPDATA%\lucidtype`), tray strings, and the Win32 manifest source are rebranded. (See HANDOFF.md for the origin story.)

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

## First tasks
See `HANDOFF.md`. **Phase 0 = rebrand** (go.mod module, README, binary name, log dir `%LOCALAPPDATA%\lucidtype`, tray strings). Then get `PROJECT.md` signed off. Then Phase 1 (cleanup end-to-end). Then Phase 2 (review window).
