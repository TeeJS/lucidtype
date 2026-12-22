# LucidType

A productivity tool (Windows first; Mac and Linux versions too) with **three push-to-talk modes** sharing one tray app:

1. **Dictation** (Ctrl+\`, inherited from FreeWhisper) — hold a hotkey, speak, release; mic audio goes to a self-hosted faster-whisper server (Wyoming protocol) and the transcript is pasted at the cursor.
2. **Cleanup** (Ctrl+Shift+\`) — highlight text in any app, press the hotkey; the selection is sent to a "cleaner" (a local LLM via litellm, behind a pluggable interface) and the cleaned-up text replaces the selection **in place** (fixes grammar/spelling/punctuation, removes fillers, rejoins fragments).
3. **Rewrite** (Ctrl+Alt+\`) — same copy→LLM→paste-over flow as cleanup, but *restyles* the selection: Professional / Concise / Confident / Custom. Has its own endpoint/model (independent of cleanup) so it can use a larger model.

Both cleanup and rewrite open a **review/editing window** first (original vs. editable proposed, with a live selector row to switch styles and a Refine button) — nothing is applied without review. The original pane renders the words the proposal changes/removes in **bold red** (word-level diff); pure *additions* are invisible there by design — "Option B" (green additions in the proposed pane) is pre-scoped, deferred until T.J. asks.

LucidType is a fork/superset of **FreeWhisper** (`github.com/TeeJS/freewhisper`). The original FreeWhisper repo stays "just dictation"; LucidType keeps the dictation code and adds the cleanup mode. See `HANDOFF.md` for the origin story and `PROJECT.md` for the charter.

> **Status (2026-12-10):** v0.3.0 adds two **hands-free dictation modes** with a floating **recording bar** (see Current state). Earlier status (2026-06-09): shipped to `main` — the rebrand, the charter sign-off, **cleanup mode**, **rewrite mode**, and the **review/editing window** (live style selector + Refine; gates every cleanup/rewrite before applying), plus a **dictation reliability fix** (serial transcription + silence-hallucination filter) that also went upstream to FreeWhisper (PR #8). Latest (PRs #10–#11, field-tested): the Apply paste **preserves the selection's edge whitespace** (no more eaten trailing newline), and the review window's original pane **highlights changed words in bold red** via a hosted RichEdit. **No open feature task.** HANDOFF.md is archived — origin story only.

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

Reuses FreeWhisper's hardened machinery: hotkey registration, clipboard read/write (`paster.go`), modifier-neutralized Ctrl+V (and a new Ctrl+C built the same way), settings GUI, config, tray, build. **The UI is Fyne** (`ui_*.go`, cross-platform so it can run on macOS later); Windows-only pieces sit behind small seams in `platform_windows.go` / `notify_windows.go`.

## Pluggable cleaner
Define a `Cleaner` interface (text in → cleaned text [+ optional structured suggestions] out). **v1 implementation: LLM via litellm** (`POST /chat/completions`). LanguageTool (local Java HTTP server returning offset/replacement suggestions) can slot in later as a second implementation — the maintainer is *not married to one engine*.

## Rule: take the user to the setting, never send them looking (T.J., 2026-12-10)
Applies to this repo and to Bedrock Panel, on every platform.
- **Never tell a user to go find a setting.** Every message, notice, hint or setup step that names a setting, whether LucidType's own or the OS's (Privacy & Security, Accessibility, Microphone, Keyboard, KDE Shortcuts, device access…), comes with a **button or link that opens that exact page**. For LucidType's own Settings, that means opening the right tab.
- **If the OS can't open the exact spot, that comes to T.J. before it ships.** Don't settle for "open the nearest page and list the remaining clicks".
- Privileged fixes (for example a udev rule on Linux) are an explicit button with the OS's own authentication prompt. Never ask the user to type terminal commands.
- **Every review checks every new or changed user-facing string for this.** A path like "Settings → X" with no action attached is a bug.

## Conventions (inherited from FreeWhisper — keep these)
- Single `config.json` (gitignored); `config.example.json` committed. No config sprawl.
- Commit early/often; **PR-per-feature**; merge to `main`. **Branch before committing on `main`.**
- Back up before modifying (git covers tracked files with a clean tree).
- Clear, idiomatic Go; comment generously around Win32/COM — the maintainer is new to programming, so explain *why*, one concept at a time.
- Manual integration testing; unit tests where logic is pure (e.g. `vad_test.go`).

## Maintainer context
**T.J.** — experienced infrastructure/sysadmin (Windows domain, Docker, homelab, self-hosted AI stack incl. litellm) but **new to most programming**. Explain *why*, not just *what*. **Asking a question or reporting an issue is NOT approval to start coding** — it's an invitation to discuss; present options, get sign-off, then build. Three failed attempts = stop and research.

## EDR / corporate-machine reality (learned the hard way in FreeWhisper)
Managed corporate machines often run **EDR + clipboard DLP**. Lessons that apply *directly* to cleanup mode (which leans hard on the clipboard):
- **Clipboard restore can RACE the target's paste** on DLP machines → the *old* clipboard pastes instead of your text. FreeWhisper fixed this by making clipboard-restore opt-in (default: leave our text on the clipboard). The copy→clean→paste-over flow must be designed with this in mind.
- **Synthetic Ctrl+V/Ctrl+C must neutralize held chord modifiers** (the `sendCtrlV` atomic-batch fix) or you get Ctrl+Alt+V etc.
- Debugging mindset: the `%LOCALAPPDATA%` log tells you *which stage* failed — read it before guessing.

## Lessons learned (build sessions — read these)
- **⚠️ NEVER run raw-socket scripts via PowerShell on this machine.** A `powershell -Command` one-liner that opened a TCP socket was flagged by Windows Defender as `Trojan:Win32/ClickFix` and blocked. Use ordinary tools (e.g. `curl`/`Invoke-RestMethod` to HTTP endpoints is fine; raw `System.Net.Sockets.TcpClient` from a `-Command` string is not). When you need info from a service, prefer normal CLI tools or ask T.J. to paste output.
- **Dictation transcribes chunks SERIALLY, in order** (`startStreamingConsumer`). The original FreeWhisper design fired one parallel Wyoming connection *per chunk*; faster-whisper serves a single session per connection, so concurrent connections got crossed/dropped/timed out → dropped, duplicated, reordered text. One connection at a time, paste each as it lands. The whole `orderedPaster` reassembly layer is gone. (Fixed here and upstream.)
- **Whisper hallucinates filler on near-silent chunks** ("Thanks for watching!", a lone "you", "Pfft"). `isLikelyHallucination` (in noisegate.go) drops a chunk when its *entire* transcript is a known stock hallucination. It's a denylist — extend it as new ones appear in the log. Parakeet does it too ("Mm-hmm.", "Yeah."); a lone "yeah"/"yes" is on the list on purpose (T.J., 2026-12-12: Cleanup turned a made-up "Yeah" into "Yes", which reads as approval to an AI tool).
- **VAD calibration can swallow a whole recording** (fixed 2026-12-12). `vad.go` reads the room's noise floor from the first 200 ms and sets threshold = floor × 3. If the user is already talking softly, the "floor" is their voice: on TJS-DELL floors of 800–1500 slipped under the old 1500 ceiling, thresholds hit 2500–4500, and a 48 s recording kept 0.5 s of voice ("chunk dropped by noise gate" bursts in the log). Now the floor is the 3rd-quietest of the 10 frames and the ceiling is 400 (real rooms measure 3–14). In the log, a `speech threshold` in the thousands on the `recording stopped` line is the signature.
- **The speech server takes ~20–30 s per piece at most.** Parakeet runs via tboby/wyoming-onnx-asr, which calls onnx-asr with no VAD; onnx-asr's models top out around 20–30 s per request. So recordings must stay split. Hands-free (`StartHandsFreeRecording`) cuts at a 1 s pause, at the normal pause once a piece passes 15 s, and hard at 20 s; Live at pauses and the window keep the Settings pause so text still appears as you talk.
- **Prompts live in DATA, never in Go code.** Cleanup's prompt + rewrite's custom prompt are config fields; the three rewrite presets live in `rewrite_prompts.json` (embedded only as shipped defaults) and in the user's `config.json`. The maintainer is firm: prompts must be editable without recompiling.
- **litellm/GLM reasoning is wasted latency for these tasks.** `glm-4.7-flash` is a reasoning model; disable "thinking" by sending `chat_template_kwargs: {"enable_thinking": false}` in the request (~6s → ~1.4s). OpenAI-style `reasoning_effort`/`thinking` params are ignored by this server. Exposed as `cleaner_enable_reasoning` / `rewrite_enable_reasoning` (default off).
- **Cleanup & rewrite share `runReviewFlow`** (copy → `sendCtrlC` → wait for clipboard *sequence number* to change → read → show the review window → on Apply, restore focus to the source window and paste-over with `sendCtrlV`). The sequence-number guard (`GetClipboardSequenceNumber`) prevents pasting stale clipboard text; single-flighted across both modes; **every failure path / Cancel bails WITHOUT pasting** so the selection is never lost. `transformText(option, text)` is the per-option LLM call the window invokes (cleanup, or a rewrite style, switchable live + Refine).
- **z-order ≠ foreground focus.** After a global hotkey the source app is still foreground, so we're a *background* process; `SetForegroundWindow` is blocked by foreground-lock, but z-order is NOT — force a window to the front with a `SetWindowPos` topmost→not-topmost toggle (`bringToFront` in paster.go), and pair it with `forceForeground` (the `AttachThreadInput` dance) for keyboard focus. Trigger it *after* the modal loop is pumping (brief delay + `Synchronize`), not before the window is shown.
- **TrimSpace eats the selection's edge newlines.** Both the LLM response (`cleaner_llm.go`) and the final edited text (`cleanup.go`) get `TrimSpace`'d — necessary, models add stray whitespace — so a selection copied *with* its trailing blank line pasted back without it and the spacing below collapsed. `edgeWhitespace` (cleanup.go) captures the original's exact leading/trailing whitespace and re-attaches it right before the Apply paste. The trims stay; only the original's own edge spacing is restored.
- **The review diff colors only the ORIGINAL pane** (word-level LCS in `diff.go` — pure, tested; segments always rejoin to the original byte-for-byte, so the diff can only affect color, never content; capped at 2000 words/side to protect the GUI thread). Changed words = bold + RGB(220,0,0) (theme color `colorNameDiffRed` in ui_app.go; everything else follows the system light/dark theme) — plain `darkred` RGB(139,0,0) field-tested too close to black. Pure *additions* are invisible by design; T.J. hit this with a Custom prompt, understood it, and deferred "Option B" (green additions in the Proposed pane) until it bothers him — if he asks, build it without re-litigating.
- **Fyne UI (replaced walk, 2026-12).** Lessons:
  - **Threads:** Fyne owns the main goroutine (`runUI` → `a.Run()`). Touch widgets only on Fyne's thread: from other goroutines use `fyne.Do` (fire-and-forget) or `fyne.DoAndWait` (blocks — never call it FROM Fyne's thread, it deadlocks).
  - **Keys:** a focused Entry gets shortcuts first and swallows ones it doesn't know, so the review box is a custom entry (`reviewEntry`) that handles Ctrl+Enter / Esc itself; the canvas handlers cover the no-focus case. Settings: Enter in a one-line field saves, Esc cancels.
  - **Scroll areas don't resize their content when a row is shown/hidden** — `relayout` in ui_settings.go resizes each tab's content by hand. Word-wrapped labels inside a scroll area mis-measure their height, so hint text is pre-broken (`wrapText`) instead of word-wrapped.
  - **Review scroll sync** reaches the Entry's private scroll area by reflection (`entryScroller`, checked against v2.8.4). If a Fyne upgrade breaks it, the log says "scroll sync unavailable" and the panes just scroll separately.
  - **Tray:** Fyne's `desktop.App` tray (fyne.io/systray); icons are PNG (`icon.png`, `icon_recording.png`). **Notices do NOT use Fyne's `SendNotification`** — on Windows it spawns PowerShell (EDR red flag). `showTrayNotice` posts a native balloon on Fyne's own tray window instead.
  - **Testing tip:** GLFW only learns the mouse position from real mouse moves, so scripted wheel events land where the last click was.
- **The recording bar (v0.3.0; code name "pill", `pill*.go`) must NEVER take keyboard focus**, or the paste lands in the bar instead of the user's app. Users see "recording bar"; code identifiers and the saved config values (`pill`, `pill_polished`, `pill_pos`) keep "pill" so existing configs keep working.
  - **Both platforms:** GLFW's `FocusOnShow` hint is turned off around `Show` (`showPillWindow`). **Windows:** `WS_EX_NOACTIVATE | WS_EX_TOOLWINDOW | WS_EX_TOPMOST`. Keep the tool-window style: it keeps the bar off the taskbar and out of Alt+Tab, which would otherwise be a focus path. **Mac:** an isa-swizzled subclass (`canBecomeKey/MainWindow = NO`) plus the private `_setPreventsActivation:YES`. That's proven necessary: without it a click on the bar activates LucidType.
  - **Rounded corners and the blue outline are drawn by the window itself** (Windows 11 DWM corner preference + `DWMWA_BORDER_COLOR`; Mac: the content layer's `cornerRadius` + border), both coloured from the one `pillBorderColor()`. A Fyne-drawn stroke gets clipped by the rounding.
  - **Dragging doesn't use Fyne's drag events.** On the Mac they never arrive: AppKit delivers the drags to the window, but a can't-be-key window doesn't pass them on to GLFW. On Windows they jitter, because the window moves under the pointer. Both platforms use the shared `pillFollowMouse`: from the grip's `MouseDown`, poll the primary button every ~16 ms and move by the OS cursor's screen delta. On Windows, check `SM_SWAPBUTTON` for left-handed mice. The saved spot is fractions of the work area (convention written once on `PillPos` in config.go).
  - **Every in-app config write holds `configWriteMu`** across read → Save → Store (Settings Save, tray mode switch, drag/Reset). Settings Save merges the live mode and position, so a tray switch or drag made while Settings is open isn't undone.
  - **Testing tip (Mac):** scripted CGEvent clicks and drags on the bar don't fire (the hover shows, the tap doesn't). Check the bar's buttons and dragging there with a real human click. On the Mac the "tray menu" is a plain click on the menu-bar icon.
- **Linux port (v0.4.0; `*_linux.go`, `internal/linux/uinput`, `packaging/linux`).** Scope is KDE Plasma on Wayland, T.J.'s Kubuntu box; other desktops are untested. Charter: branch `docs/linux-port-charter`.
  - **KDE owns the hotkeys.** They go through the desktop's GlobalShortcuts portal as named actions; the key in LucidType's config is only the first proposal. Settings shows KDE's key and a button that opens KDE's shortcut window (`openDesktopHotkeySettings`). That window opens behind others or stays minimized unless KWin itself raises it, hence the small KWin script (`raiseSystemSettings`).
  - **Cleanup/Rewrite read the primary selection, no keystroke** (`readSelectedText`). A pressed Ctrl+C failed on the first press of every hotkey because the user's fingers were still on the modifiers (the app saw Ctrl+Shift+C). Wayland can't tell us which keys are held, so "wait for release" is a guess. Ctrl+C is only the fallback.
  - **Paste is Ctrl+V on a virtual keyboard (`/dev/uinput`)**; the `.deb`'s udev rule (`uaccess`) grants access. Terminals aren't supported (they paste with Ctrl+Shift+V).
  - **LucidType's windows are X11 (XWayland)**, because Wayland lets an app neither place a window nor keep it from taking focus. The recording bar is an override-redirect window. Hotkeys, clipboard and paste don't go through X11.
  - **Notices use the desktop's notification service directly** so they can time out (8 s, 15 s for errors).
  - **Never test on T.J.'s desktop session from an agent** (hidden test sessions put crash notices on his screen, 2026-12-10). The Linux agent builds, runs unit tests and reads logs; T.J. does the hands-on checks.
  - **Not done / not tested at release** (T.J. closed testing 2026-12-11, "ship as is"): hotkeys and paste after log-out and after reboot; the trailing-newline check; a third app. The charter's "Fix typing access" button (D3) isn't built: missing `/dev/uinput` access shows only the "couldn't press Ctrl+V" notice. The setup window doesn't mention terminals.
- **Claude for Cleanup/Rewrite: one process kept open (`claude_keep.go`, Windows only so far; charter `docs/ai-speed-charter.md`, measured 2026-12-17).**
  - **Where the time went:** a new `claude -p` per request cost about 1.5 s of start-up, and with no `--model` Claude Code used whatever model T.J. last picked for coding, which "thinks" silently before every answer. That thinking can't be switched off on current models (`MAX_THINKING_TOKENS=0` and `alwaysThinkingEnabled=false` do nothing); the only levers are the model and `--effort low`. So LucidType **always passes `--model` and `--effort low`** (`claudeModelArgs`). Setting: `claude_model` (haiku, the default T.J. chose / sonnet / default), one for both modes; its dropdown shows under the AI picker on both the Cleanup and Rewrite tabs, kept in step by `linkClaudeModelSelects`. Live checks against the real Claude: `claude_keep_live_windows_test.go` (opt-in, `LUCIDTYPE_LIVE_CLAUDE=1`).
  - **Typical times, one open process:** Haiku 0.7 s, Sonnet 1.0 s, the old default model 1.6 s; the local LLM is 0.67 s. Blind-graded accuracy on 60 requests each: Sonnet 0 real mistakes, Haiku 4, the local qwen 9.
  - **The open process runs in stream-json mode** (`--input-format stream-json --output-format stream-json --verbose`). Plain `-p` can't be pre-started: it quits after ~3 s without stdin.
  - **The prompt travels with each text** (`<instructions>` + `<text>`, under a fixed frame system prompt: `claude_frame_prompt.txt`; config `claude_frame_prompt` overrides it and is normally absent, so a fix to the shipped text reaches everyone). A system prompt can't be changed in a running process, and this way one process serves Cleanup and every style. Blind-graded equal to "prompt as system prompt" (which is still what the fresh-start fallback and Mac/Linux use).
  - **`/clear` after every request, and never trusted.** Without it each request carries all earlier texts. Claude Code answers `/clear` with a `conversation_reset` line plus a zero-token result carrying a NEW `session_id`; `reset` requires all of that, the next answer must come from that session, and a loose size check backs it up. `/clear` in stream input is not documented, so if an update breaks it the checks fail, the process is replaced, and the request is redone with a fresh `claude -p`. A reset leaves about 120 tokens of overhead; it holds none of the earlier text.
  - **Don't ask the model to quote its own context as a test probe**: it trips a safeguard error. Use a planted code word and ask for that instead.
  - **No claude.exe left behind:** the child is put in a Windows job object with kill-on-close (`tieChildToUs`), so it dies with LucidType even on a crash.
  - **Mac/Linux still start Claude per request** (`keepClaudeOpenSupported = false`) until the open process is tested there.
- **Codex for Cleanup/Rewrite (`cleaner_codex.go`, `codex_models.go`; charter `docs/ai-speed-charter.md` Part 2, measured 2026-12-17).**
  - **Ask the Codex we run for its models (`codex debug models`), never read `~/.codex/models_cache.json`.** That file is shared by every copy of Codex on the PC and rewritten by whichever ran last. On 2026-12-17 T.J. had an old npm `codex` (0.154.0, the one LucidType found on PATH) and the Codex desktop app's newer bundled copy; the app wrote nine models, the old CLI was allowed two, and every saved model failed with "not supported when using Codex with a ChatGPT account". It looked like an account limit; it was a version mismatch. (Confirmed 2026-12-18: T.J. replaced the npm copy with OpenAI's installer build, 0.179.0 at `C:\Programs\Codex\bin`, and the same model was accepted.)
  - **A refused saved model falls back to Codex's own default for that request** (no `-m`), is remembered for 10 minutes so later requests skip the doomed try, and the user is told through `postTransformNotice` (`transform_notice.go`): a line with a button in the review window, or a tray notice plus Settings once per run when there is no review window. Use that path for any future "it worked, but not as you set it up" message.
  - **How Codex is run:** `--ignore-user-config` (skips the user's plugins, MCP servers, model and "high" effort; the sign-in is kept), `model_reasoning_effort=low` (the lowest every model accepts; `minimal`/`none` are refused), `--disable` for the agent extras in `codexFeaturesOff`, and `model_instructions_file` pointing at a one-line instructions file (`codex_instructions.txt`, embedded default; `codex_instructions` in config.json overrides it, empty = default, so a shipped fix reaches everyone). **Don't disable `code_mode_host`**: Codex then prints an error on every run. An unknown `--disable` name is a hard error, so `runCodexCLI` learns such names from Codex's error and leaves them out.
  - **A config.toml that says where requests go is kept** (`codexConfigRoutes`: `model_provider`, `profile`, `[model_providers.*]`, a base URL, a credentials store): for those users `--ignore-user-config` would break Codex, so they get the 0.4.1 way plus the other trims.
  - **Where the time goes:** about 0.3 s to start, 0.8 s connecting, and 2.3 s before OpenAI's first word even for a one-word answer. Input went from about 15,000 tokens to 9,000, but prompt size isn't the driver. A tenth of the old time is out of reach for Codex; it is the slow choice by nature. Not done (T.J., 2026-12-17): Codex's paid "fast" tier.
  - **Measured through the real code (three of each, taking turns, same model and text):** 0.4.1's arguments 13.6 / 10.4 / 8.6 s, the new ones 4.7 / 4.6 / 5.3 s. T.J.'s saved `gpt-6.2-sol`, untouched: refused, answered by Codex's default in 6.7 s and 5.8 s.
  - **A 16 s first request after an idle was the disk, not Codex's settings.** On 2026-12-17 T.J.'s npm Codex lived on `D:`, which is a USB hard disk (WD easystore) that Windows puts to sleep after 20 minutes. `codex.exe` is 284 MB; after a 30-minute idle every local step was about ten times slower (3 s before its first log line, thread start 2.8 s instead of 0.12 s) and the same request a minute later took 5.1 s. Not fixable in LucidType. **T.J. moved Codex to the internal SSD on 2026-12-18** (`C:\Programs\Codex\bin`): the first request after a 39-minute idle took 5.4 s in real use, and 7.5 s after six hours. The Go toolchain, GOCACHE and these repos are still on that USB disk, which is why a first build after a break crawls.
  - **A running LucidType keeps the PATH it started with.** Right after Codex was reinstalled in a new folder it logged "Codex isn't installed" until LucidType was restarted.
  - **Codex on Windows spawns no PowerShell for us:** its "shell snapshot" step isn't supported for PowerShell and is skipped (seen in its debug log, `RUST_LOG=debug`).
  - **Re-measure with** `LUCIDTYPE_LIVE_CODEX=1 go test -run TestCodexSpeedLive -v .` (old arguments against new, taking turns).
- **Speech to text on this PC (Windows; charter `docs/local-speech-charter.md`, approved 2026-12-18).**
  - **Inside lucidtype.exe, loaded only when on.** T.J. rejected a helper program outright. The sherpa-onnx Go package links its DLLs at load time, so LucidType doesn't use it: a cgo shim in `speech_local_windows.go` calls `LoadLibraryExW` / `GetProcAddress` / `FreeLibrary` on `sherpa-onnx-c-api.dll` + `onnxruntime.dll` (beside the exe). The exe's import table must never list them (check with `objdump -p`). Header: `third_party/sherpa-onnx/c-api.h`, same version as the DLLs (`SHERPA_VERSION` in `packaging/windows/fetch-speech-engine.ps1`).
  - **The DLLs ship with LucidType** (installer + portable zip, T.J.'s choice), signed in CI before the exe is built; the release exe carries their SHA-256 (`-X main.speechEngineSHA256` / `speechEngineRuntimeSHA256`) and refuses swapped files. Dev builds skip the check (logged).
  - **Models are downloaded data**, SHA-256 checked (`speech_models.go`, tests run on every OS), to `%LOCALAPPDATA%\lucidtype\speech-models`. Pin hashes to OUR copy: k2-fsa replaces archives in place (Parakeet v3 changed size between Nov and Dec 2026). Mirror: `.github/workflows/speech-models.yml` on a `speech-models-v*` tag.
  - **Parakeet v3** default (~840 MB while on, 20 s of speech in 2.6 s), **Parakeet 110M** light (~330 MB, 1.0 s). Threads = half the CPUs (12 was slower than 6). Audio goes in at 48 kHz; the engine resamples.
  - **Crash marker** `speech-engine-in-use` in the data folder: a crash while loading/transcribing switches the next start back to the server, with a notice and Settings → Dictation.
  - Live check: `LUCIDTYPE_LIVE_SPEECH=1` (see the top of `speech_local_live_windows_test.go`).
- **The synthetic Ctrl+C can arrive as a plain "c" if the hotkey chord is released within microseconds** (`sendCtrlChord` borrows a Ctrl that `GetAsyncKeyState` still reports down but is already up). Seen only with scripted, instant chords in testing; a human hold doesn't hit it. Pre-existing — not changed by the Fyne move.
- **PowerShell 5.1 mangles embedded double quotes in args to native exes** — a `gh pr create --body "...with "quotes"..."` exploded mid-string into stray arguments. Write the body to a file and pass `--body-file` instead.
- **Working style (reinforced the hard way):** follow explicit instructions literally; don't over-engineer beyond what's asked. When T.J. repeats a concern with frustration, STOP, re-read, and do exactly what was said.

## Build
```powershell
go build -ldflags="-H windowsgui -s -w" -o lucidtype.exe
```
`-H windowsgui` suppresses the console; `-s -w` strips symbols. For Speech to text: On this PC, run `packaging\windows\fetch-speech-engine.ps1` once to put the two engine DLLs next to the exe (gitignored). Fyne needs cgo, so a C compiler must be on PATH (WinLibs gcc here).

**Manifest: exactly one, and it comes from gcc.** WinLibs gcc links its own default manifest (`asInvoker` + `longPathAware`) into every exe, and binutils won't merge a second one ("multiple non-default manifests"), so we no longer embed our own. `rsrc_windows_amd64.syso` carries **only the icon**; DPI awareness (per-monitor v2) is set in code at startup (`setProcessDPIAware`). After changing `icon.ico`, rebuild the blob:
```powershell
rsrc -ico icon.ico -arch amd64 -o rsrc_windows_amd64.syso
```
`rsrc` is a one-time `go install github.com/akavel/rsrc@latest` (lands in `D:\GoData\bin`). A different C toolchain (e.g. MSYS2 in CI) may ship a different default manifest — check the built exe.

## Go toolchain
Go 1.27.5 lives **entirely on D:** — `D:\Go` (GOROOT, auto-detected) + `D:\GoData` (GOPATH/GOCACHE). Restart shells to pick up the PATH. (Details in HANDOFF.md.)

## Current state
**Next release, v0.4.2 (on `main`, not yet tagged): Cleanup and Rewrite through Claude and Codex are faster**, and (branch `feature/local-stt`) **Windows speech to text on this PC**, no server needed; the portable download becomes `lucidtype-windows-portable.zip` (exe + 2 engine DLLs). See Lessons learned. Charter: `docs/ai-speed-charter.md` (signed off by T.J., 2026-12-17). Claude (PR #33): on Windows one Claude Code stays open (`claude_keep.go`) and a new **Model** setting (Haiku default, Sonnet, Claude Code's own default) sits under AI on the Cleanup and Rewrite tabs; typical 0.6 s instead of about 3.9 s. Codex (PR #34): the model list comes from the installed Codex, a refused model falls back to Codex's default with a notice, and Codex runs trimmed; about 4 to 5 s instead of about 11. AI errors that a setting fixes (time limit, AI not set up, program not installed) carry their Settings tab (`ai_errors.go`), shown as a button in the review window and as notice-then-Settings in hands-free. Release notes: `docs/release-notes-v0.4.2.md`. The beta release also depends on PRs #31 and #32, which this work did not approve.

**v0.4.0 (2026-12-11) adds the Linux version** (`.deb`, KDE Plasma on Wayland): dictation in all four modes, the recording bar, Cleanup and Rewrite, field-tested by T.J. on Kubuntu. Notes: `docs/release-notes-v0.4.0.md`; details under "Linux port" in Lessons learned. Build: `go build -ldflags="-s -w -X main.version=<v>" -o build/lucidtype .` then `VERSION=<v> packaging/linux/build-deb.sh build/lucidtype`.

**v0.3.0 (2026-12-10) adds hands-free dictation:** Settings → Dictation → Dictation mode now offers **Live at pauses / LucidType window / Hands-free – raw / Hands-free – polished**, also switchable from the tray menu. The hands-free modes show the **recording bar**: press the hotkey to start and again to stop, then one paste (Raw, or Cleanup / a Style in polished; a click on the bar applies to that recording only). Its X cancels at any time (Esc was dropped, T.J. 2026-12-10). It can be dragged by its ⋮ grip, and the tray's "Reset recording bar position" (hands-free modes only) puts it back. Charter: `docs/recording-bar-charter.md`; notes: `docs/release-notes-v0.3.0.md`.

Dictation, cleanup, rewrite, and the **review/editing window** all ship on `main` (LucidType PRs #1–#11; FreeWhisper #8). The review window (live style selector + Refine; original vs. editable proposed; changed words bold-red in the original pane) gates every cleanup/rewrite before it's applied, and the Apply paste preserves the selection's edge whitespace. **No open feature task** — the only pre-scoped follow-up is "Option B" (green additions in the Proposed pane), deferred until T.J. asks. `HANDOFF.md` is archived (origin story only).

## Windows installer (v0.4.1; T.J. asked for it 2026-12-11)

Windows ships two files: the portable `lucidtype-windows-portable.zip` (exe + the two speech engine DLLs) and `lucidtype-setup.exe` (NSIS 3, `packaging/windows/lucidtype.nsi`, built by `packaging/windows/build-installer.ps1` from the already-signed exe).
- **Where Windows keeps `config.json`** is one rule, `windowsConfigDir` in `paths_installed.go` (pure, tested on every OS): `installed.marker` next to the exe (the installer writes it) → `%APPDATA%\LucidType`, no choice; else `settings-location.txt` next to the exe (`exe` or `profile`, the user's choice); else an old `config.json` next to the exe → stay there and ask once (`askSettingsLocation`); else (fresh download) the profile. The choice is offered in three places, all in `ui_settingslocation.go`: the one-time question, the setup's Welcome step, Settings → General → Keep settings. Changing it saves the running config to the new place and keeps any file already there as `config.json.before-<stamp>` (T.J., 2026-12-11).
- **Program Files, never AppData, for the program** (endpoint security blocks executables in AppData). Only data goes to `%APPDATA%`.
- **Setup runs as an administrator who may be a different account** from the user. So: "start with Windows" is a shortcut in the all-users Startup folder, not an HKCU Run key, and the "Start LucidType now" box uses `runasoriginaluser`.
- **The installer finds a running LucidType by a fixed-name mutex** (`Local\LucidType-Running`, `markRunningForInstaller` in `instance_windows.go` = `RUNNING_MUTEX` in the .nsi). Keep the two names in step.
- **Never rename the uninstall registry key (`UNINST_KEY` in the .nsi) or the install folder**: Windows would list a second LucidType instead of upgrading the first.
- **The uninstaller is signed by compiling the .nsi twice**: a stub writes the uninstaller at build time, it gets signed, and the real setup carries it. NSIS otherwise creates the uninstaller on the user's PC, unsigned. The build script does all of it.
- **"Start LucidType now" hands the exe to explorer.exe** so it starts un-elevated. If Setup was approved with a different administrator account it may start under that account.
- A release passes `-Sign { ... }` so the uninstaller and the setup are both signed. No auto-update; a portable copy's settings are not imported (first run shows setup).

## Warm mic (T.J., 2026-12-22; `warmmic.go`)
Windows only. One capture stream runs in standby holding the last 450 ms; a press arms it (`ChunkedRecorder.arm`) instead of opening the mic. Anything a user should only notice on a real press (notices, input level, log lines) goes through `onceArmed`. It closes while the session is locked, never on idle (T.J. chose that over idle close). Every dictation paste gets a trailing space (T.J. chose every paste over only after sentence punctuation).

## Releasing: the Mac build (T.J.'s rule, 2026-12-11)

Pushing a `v*` tag runs `.github/workflows/release-mac.yml`, which builds, signs and notarizes the Mac zip
onto a draft release. GitHub is short of Apple-silicon runners, so that job is sometimes cancelled at
15 minutes without running a step. Rerun it at once (`gh run rerun <run-id> --failed`). **If there is still
no Mac build one hour after the tag was pushed, stop waiting: build, sign and notarize on T.J.'s Mac
(`packaging/mac/build-app.sh`, then `packaging/mac/release.sh sign | notarize | zip`) and upload the zip to
the draft release. Do not ask first.**

## Releasing: betas (T.J., 2026-12-12)

A tag like `v0.4.2-beta.1` (only the `-beta.N` form is accepted) runs the same two workflows and builds all
four files (Windows exe and setup, Mac zip, .deb), named with the full beta version. `attach-to-draft.sh` marks the draft as a **pre-release**, so
once published it never becomes the "latest" release the README links to. Where a field takes only plain
numbers (the Windows installer's version fields, the Mac Info.plist) it gets `0.4.2`; the app's own version
(tray menu) shows `0.4.2-beta.1`; the `.deb` package version is `0.4.2~beta.1`, which Debian sorts before
`0.4.2`. A beta may be tagged on an unmerged branch to field-test it before merging.

## Releasing: Windows and Linux are built on GitHub too (T.J., 2026-12-11)

The same `v*` tag runs `.github/workflows/release-windows-linux.yml`: it builds `lucidtype.exe` and
`lucidtype-setup.exe`, signs both (and the uninstaller) with Azure Artifact Signing, builds the `.deb`,
and attaches all three to the same draft (`packaging/attach-to-draft.sh`, shared with the Mac job). So a
release is: push the tag, wait for the draft to hold four files, have T.J. review the notes, publish.
No stored secret: GitHub signs in to Azure by OIDC through the repo's `release` environment (federated
credential `lucidtype-release`; this repo presents the name-only subject
`repo:TeeJS/lucidtype:environment:release`). Dry run without a release: push a `ci/release-**` branch or
use Run workflow. The job fails unless all four exe files verify as signed. Fallback if Azure signing is
down: build and sign on the build PC with `packaging/windows/build-installer.ps1 -Sign` and upload by hand.
