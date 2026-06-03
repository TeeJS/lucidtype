# LucidType — Handoff to the first build session

> **🗄️ ARCHIVED — 2026-06-02.** Phase 0 (rebrand), the charter sign-off, and Phase 1 (cleanup mode end-to-end, plus a dictation-reliability fix) all shipped. This doc is kept for historical context only; it is no longer the source of truth — see `CLAUDE.md` and `PROJECT.md`.

One-time onboarding for the first LucidType session. Read this **+ `CLAUDE.md` + `PROJECT.md`** before starting. After the first commits, archive this.

## What this is
LucidType = FreeWhisper (push-to-talk dictation) **plus** a new push-to-talk **text-cleanup** mode, in one Windows tray app (two hotkeys, shared tray). It was forked from FreeWhisper at the end of a long FreeWhisper session (dictation shipped, plus a full mic-tooling arc: device selector, input-level slider, live test meter). The original `github.com/TeeJS/freewhisper` stays "just dictation"; **this** repo is the superset.

**This repo was seeded from FreeWhisper's code + full git history.** As of this handoff the code is still branded `freewhisper` — rebranding is **Phase 0** below.

## Decisions already made (do NOT relitigate)
1. **New repo, combined app.** Two hotkeys, shared tray: dictation (existing) + cleanup (new). The original FreeWhisper repo is left untouched/simple.
2. **Cleanup flow:** hotkey → synthetic **Ctrl+C** (selection stays highlighted) → read clipboard → cleaner → **Phase 1:** clipboard + **Ctrl+V** replaces the selection in place; **Phase 2:** review window.
3. **Program-agnostic** via Ctrl+C/Ctrl+V (works wherever they do: Outlook, Teams, browsers, editors).
4. **Engine: local LLM via litellm** (OpenAI-compatible HTTP), behind a **pluggable `Cleaner` interface** so other engines can be added later. T.J. is "not married to one engine." (LanguageTool = local Java HTTP server returning offset/replacement suggestions — easy to add later. Harper = Rust LSP, awkward from Go — deprioritized.)
5. **Hotkey-triggered, NOT live.** Live/as-you-type needs a global keyboard hook = EDR/keylogger profile = avoided (same reason FreeWhisper avoids hooks).
6. **No new GPU models** (no spare VRAM); use the existing litellm endpoint. CPU/RAM plentiful.

## Reuse map — what's already here vs. what's new
**KEEP & REUSE (FreeWhisper's hardened code, already in this repo):**
- `main.go` — hotkey wiring, tray, config load, the paste consumer.
- `paster.go` — clipboard read/write; `sendCtrlV` (atomic, modifier-neutralizing). **Add a `sendCtrlC` the same way.**
- `settings.go` — walk GUI framework.
- `config.go` — Config struct, load/save; `hotkeymap.go` — hotkey name parsing.
- `recorder.go` / `vad.go` / `transcriber.go` / `indicators.go` / `audiodevices.go` / `audiolevel.go` — dictation-specific; keep, don't touch for cleanup.
- manifest, icons, build.

**NEW (to build):**
- A `Cleaner` interface + an **LLM/litellm** implementation (HTTP client to OpenAI-compatible `/chat/completions`).
- `sendCtrlC()` in `paster.go` (mirror `sendCtrlV`).
- A cleanup orchestrator: second hotkey → copy → clean → paste-over.
- Config additions: cleanup hotkey chord, litellm endpoint/model/key, system prompt, Phase-1 default (paste vs. review).
- Settings UI additions for the above.
- **Phase 2:** a walk review window (original / editable proposed / Apply).

## Hard-won lessons from the FreeWhisper session (apply to cleanup)
- **Clipboard restore race:** restoring the user's prior clipboard can race the target's paste on DLP/corporate machines → the *old* text pastes. FreeWhisper made restore opt-in (default = leave our text on the clipboard). The copy→clean→paste-over flow touches the clipboard heavily — design with this in mind. (See FreeWhisper `paster.go` `Paste()` and `restore_clipboard`.)
- **Modifier neutralization:** `sendCtrlV` lifts any held chord modifiers in one atomic `SendInput` batch (else Ctrl+Alt+V etc.). `sendCtrlC` must do the same.
- **EDR (FortiEDR) + clipboard DLP** on the work laptop make synthetic input/clipboard touchy; read the `%LOCALAPPDATA%` log to isolate which stage fails. (On the work PC the real culprit for "bugs" was often the *mic*, not the code — debug by stage, from the logs.)
- **The "paste over selection" trick works** because Ctrl+C leaves the selection highlighted; Ctrl+V overwrites it.

## Phase 0 — rebrand (first coding task)
- `go.mod`: `module github.com/TeeJS/freewhisper` → `github.com/TeeJS/lucidtype`.
- `README.md` and the `CLAUDE.md` build line: freewhisper → lucidtype.
- Binary name `lucidtype.exe`; log dir `%LOCALAPPDATA%\lucidtype`; `test.wav`/config path comments; tray title/tooltip strings.
- Confirm it still **builds** and **dictation still works**.
- Commit: "Phase 0: rebrand FreeWhisper → LucidType".

## Then
- Get `PROJECT.md` charter **signed off** (resolve its Open decisions).
- **Phase 1:** cleanup end-to-end (copy → litellm → paste-over) behind the second hotkey.
- **Phase 2:** the review window.

## Environment / context pointers
- **Go toolchain on D::** Go 1.26.3 — `D:\Go` (GOROOT) + `D:\GoData` (GOPATH/GOCACHE). Build with the command in CLAUDE.md. **Restart shells** for PATH.
- **FreeWhisper's memory is NOT auto-loaded here** (different project directory → separate memory namespace). The rich dictation-side history, clipboard/EDR learnings, and build/distribution notes live under the *freewhisper* project's memory: `freewhisper-review-findings.md`, `freewhisper-field-testing.md`, `freewhisper-build-and-distribution.md`, `go-toolchain-location.md`. Skim them if you need the dictation-side backstory.
- **litellm:** T.J.'s existing local LLM gateway (OpenAI-compatible). Endpoint/model = open decision (see PROJECT.md).

## Working style with T.J.
- **A question or an issue report is NOT a request to start coding** — it's an invitation to discuss. Present options, get sign-off, then build. (This was emphasized repeatedly; respect it.)
- Discuss before big changes; one concept at a time; explain *why*; idiomatic Go; comment Win32/COM generously (T.J. is new to programming).
- Commit early/often; PR-per-feature; **branch before committing on `main`**; test before merge.
- When T.J. repeats a concern or gets frustrated, stop defending — re-read with fresh eyes and broaden.
