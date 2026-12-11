# LucidType

Dictation, cleanup and rewriting for Windows and Mac, using **your own** speech server and AI. Press a hotkey in any app, speak or select text, and the result lands at your cursor. No LucidType cloud, no subscription.

LucidType grew out of [FreeWhisper](https://github.com/TeeJS/freewhisper), which stays "just dictation".

## What it does

Three hotkeys, the same on Windows and Mac. You can change them in Settings.

| Hotkey | Mode | What happens |
| --- | --- | --- |
| **Ctrl+Space** | **Dictate** | Speak; the text is pasted at your cursor. |
| **Ctrl+Shift+Space** | **Cleanup** | Select text first. Grammar, spelling, punctuation and filler words are fixed. |
| **Alt+Shift+Space** (Mac: Option+Shift+Space) | **Rewrite** | Select text first. It's rewritten as Professional, Concise, Confident or your own Custom style. |

**Cleanup and Rewrite open a review window first.** It shows your original, with the changed words in red, and the proposed text, which you can edit. You can switch styles or press **Refine** there. Nothing replaces your selection until you press **Apply**.

**Dictation has four modes** (Settings → Dictation → **Dictation mode**, or the tray menu):

- **Live at pauses:** hold the hotkey and talk. The text is pasted at each pause.
- **LucidType window:** dictate into LucidType's own window, then review the text before it's sent.
- **Hands-free – raw:** press the hotkey once, talk as long as you like, then press it again. Everything you said is pasted at your cursor.
- **Hands-free – polished:** the same, but cleaned up or restyled first.

In the hands-free modes a small recording bar appears at the bottom of the screen. It has a level meter, **Raw | Cleanup | Style▾** to change the result for this recording, and **X** to throw the recording away. The bar never takes the cursor away from the app you're typing in. You can drag it by its **⋮** handle, and **Reset recording bar position** in the tray menu puts it back.

## What you need

- **Windows 10/11 (x64)**, or a **Mac with macOS 14 or later** (Apple silicon or Intel).
- **A speech-to-text server** that speaks the [Wyoming protocol](https://github.com/rhasspy/wyoming), such as [faster-whisper](https://github.com/SYSTRAN/faster-whisper) (the same kind Home Assistant's voice pipeline uses; standard port `10300`). On **macOS 26 or later** you can use Apple's built-in on-device speech recognition instead, with no server.
- **An AI for Cleanup and Rewrite**, picked in setup: **Claude**, **ChatGPT (Codex)** or **GitHub Copilot** through their command-line tools on a plan you already pay for, or **your own AI server** with an OpenAI-compatible API (for example [litellm](https://github.com/BerriAI/litellm) or Ollama). Dictation works without an AI.

## Install

Download the latest release from [Releases](https://github.com/TeeJS/lucidtype/releases/latest):

- **Windows:** `lucidtype.exe` (code-signed). Put it in its own folder and run it. Your settings are saved next to it, so the folder is portable.
- **Mac:** `LucidType-<version>-macOS.zip` (signed and notarized by Apple). Unzip it and move **LucidType** to Applications.

On first run a **setup window** walks you through hotkeys, your speech server, your microphone (with a live level bar), your AI, and a test dictation. You can run setup again at any time from the tray menu (Mac: the menu-bar icon).

**Mac permissions:** macOS asks for the microphone on first run. Pasting needs macOS's permission too, and setup walks you through it. If you'd rather not grant it, choose **clipboard only** in setup: LucidType copies the text and you press ⌘V.

## Settings and logs

Everything is set in the Settings window (tray icon → **Settings…**). The file behind it is `config.json`; [`config.example.json`](./config.example.json) lists every field.

| | Windows | Mac |
| --- | --- | --- |
| Settings | `config.json` next to `lucidtype.exe` | `~/Library/Application Support/LucidType/config.json` |
| Log | `%LOCALAPPDATA%\lucidtype\debug.log` | `~/Library/Logs/LucidType/debug.log` (also listed in Console.app) |

The log says which step failed (copy, speech server, AI or paste), so read it first when something goes wrong.

To save the raw microphone audio of each recording for troubleshooting, set the `LUCIDTYPE_DEBUG_WAV` environment variable (any value) before starting LucidType. It writes `test.wav` beside the log on Windows, or to the Application Support folder on Mac. Leave it unset for normal use.

## Build from source

Requires Go (see `go.mod` for the version) and a C compiler, because the Fyne UI uses cgo. On Windows put gcc on PATH (for example WinLibs); on Mac, Xcode's command-line tools include one.

**Windows:**

```powershell
go build -ldflags="-H windowsgui -s -w" -o lucidtype.exe
```

`-H windowsgui` hides the console window (it's a tray app), and `-s -w` makes the file smaller. `rsrc_windows_amd64.syso` embeds the icon; the manifest comes from the C toolchain (see [`CLAUDE.md`](./CLAUDE.md)).

**Mac** (needs Xcode's command-line tools):

```sh
packaging/mac/build-app.sh            # universal LucidType.app in build/
packaging/mac/build-app.sh --native   # this Mac's architecture only, faster
```

This builds an ad-hoc-signed app that runs on the Mac that built it. Release builds are signed and notarized in CI (`.github/workflows/release-mac.yml`).

## Contributing

Issues and pull requests are welcome. [`CLAUDE.md`](./CLAUDE.md) has the design notes and the lessons learned so far (clipboard timing, focus, EDR-friendly input). Read it before changing the paste or hotkey code.

## License

[MIT](./LICENSE) © 2026 Thomas Schmitz
