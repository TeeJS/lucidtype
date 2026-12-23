# LucidType

Dictation, cleanup and rewriting for Windows, Mac and Linux, using **your own** speech server and AI. Press a hotkey in any app, speak or select text, and the result lands at your cursor. No LucidType cloud, no subscription.

LucidType grew out of [FreeWhisper](https://github.com/TeeJS/freewhisper), which stays "just dictation".

## What it does

Four hotkeys, the same on Windows, Mac and Linux. You can change them in Settings (on Linux, Settings has a button that opens KDE's shortcut window for LucidType, because KDE keeps the keys).

| Hotkey | Mode | What happens |
| --- | --- | --- |
| **Ctrl+Space** | **Dictate** | Speak; the text is pasted at your cursor. |
| **Ctrl+Shift+Space** | **Cleanup** | Select text first. Grammar, spelling, punctuation and filler words are fixed. |
| **Alt+Shift+Space** (Mac: Option+Shift+Space) | **Rewrite** | Select text first. It's rewritten as Professional, Concise, Confident or your own Custom style. |
| **Ctrl+Alt+V** (Mac: Option+Ctrl+V) | **Paste last** | Your last dictation or cleanup is pasted again. |

**Cleanup and Rewrite open a review window first.** It shows your original, with the changed words in red, and the proposed text, which you can edit. You can switch styles or press **Refine** there. Nothing replaces your selection until you press **Apply**.

**Dictation has four modes** (Settings → Dictation → **Dictation mode**, or the tray menu):

- **Live at pauses:** hold the hotkey and talk. The text is pasted at each pause.
- **LucidType window:** dictate into LucidType's own window, then review the text before it's sent.
- **Hands-free – raw:** press the hotkey once, talk as long as you like, then press it again. Everything you said is pasted at your cursor.
- **Hands-free – polished:** the same, but cleaned up or restyled first.

In the hands-free modes a small recording bar appears at the bottom of the screen. It has a level meter, **Raw | Cleanup | Style▾** to change the result for this recording, and **X** to throw the recording away. The bar never takes the cursor away from the app you're typing in. You can drag it by its **⋮** handle, and **Reset recording bar position** in the tray menu puts it back.

**Your first words are kept (Windows).** LucidType keeps the microphone open and holds the last half second in memory, so a recording starts with what you said just before you pressed the key. That audio is thrown away unless you press. The mic closes while the PC is locked. While it is open, Windows shows the mic as in use and may not sleep on its own; to turn this off, untick **Keep the microphone open** on the Audio tab of Settings.

Dictation also keeps recording for a moment after you stop, and adds a space after what it pastes so the next sentence doesn't run into it.

**History, paste last and your own terms.** The tray menu's **History…** shows the last 7 days of what you dictated and cleaned up or rewrote (words only, never audio; turn it off on the History tab of Settings), and **Copy last** puts the newest one on the clipboard. The **Terms** tab of Settings lists your names and terms and how each often comes out wrong; add, edit or remove them there, or import a CSV. Those are corrected in every mode, and Cleanup and Rewrite are told the spellings.

**Optional extras** (all off until you turn them on). Dictation tab, hands-free modes: a **stop phrase** that finishes the recording, a **send phrase** that finishes it and presses Enter (Windows and Linux), and a **rewrite phrase** of your choosing: say it near the end ("... rewrite this, politely") to restyle what you said. General tab: remove "um" and "uh", type spoken "comma", "new line", "new paragraph" and "dot" (192.168) without AI, paste with Ctrl+Shift+V for terminals, and press Enter after pasting. Audio tab: mute the PC's sound while recording (Windows). Apps tab (Windows): extra AI instructions for a particular app, picked by its window title. The History window has a search box.

**Stray sounds aren't typed.** Speech servers sometimes turn a breath, click or cough into a stock phrase ("Thanks for watching!", "Mm-hmm", a lone "Yeah" or "Yes"). LucidType drops a piece that is nothing but one of those. A sentence that contains one ("Yes, send it.") is kept. A lone "yes" you really meant, said by itself between pauses, is dropped too, so type that one.

## What you need

- **Windows 10/11 (x64)**, a **Mac with macOS 14 or later** (Apple silicon or Intel), or **Linux with KDE Plasma on Wayland** (64-bit; built for and tested on Kubuntu, other desktops are untested).
- **A speech-to-text server** that speaks the [Wyoming protocol](https://github.com/rhasspy/wyoming), such as [faster-whisper](https://github.com/SYSTRAN/faster-whisper) (the same kind Home Assistant's voice pipeline uses; standard port `10300`). On **macOS 26 or later** you can use Apple's built-in on-device speech recognition instead, with no server.
- **An AI for Cleanup and Rewrite**, picked in setup: **Claude**, **ChatGPT (Codex)** or **GitHub Copilot** through their command-line tools on a plan you already pay for, or **your own AI server** with an OpenAI-compatible API (for example [litellm](https://github.com/BerriAI/litellm) or Ollama), or **Open WebUI**. Dictation works without an AI.
  - With **Claude** on Windows, LucidType keeps one Claude Code running in the background so answers come back in about a second. The **Model** list under **AI** on the Cleanup and Rewrite tabs of Settings picks the model (one choice for both): Haiku (fastest, the default) or Sonnet (most accurate).
  - With **ChatGPT (Codex)**, LucidType runs Codex without your Codex plugins and coding settings, so a request takes about 5 seconds instead of 7 to 10. Codex is the slowest of the choices: most of that time is OpenAI answering. **Settings → Cleanup** (and **Rewrite**) **→ Model** lists only the models your installed Codex allows; **Codex's own default** is the safe choice.

## Install

Download the latest release from [Releases](https://github.com/TeeJS/lucidtype/releases/latest):

- **Windows, installer:** `lucidtype-setup.exe` (code-signed). It installs LucidType to Program Files (it asks for an administrator once), adds a Start menu shortcut and, if you tick the box, starts LucidType with Windows. Uninstall it from Windows' Apps list; your settings are kept.
- **Windows, portable:** `lucidtype.exe` (code-signed). Put it in its own folder and run it. Nothing is installed. Your settings are saved in your user profile, or next to the exe if you want a truly portable folder: you choose in the first-run setup, and later in **Settings → General → Keep settings**.
- **Mac:** `LucidType-<version>-macOS.zip` (signed and notarized by Apple). Unzip it and move **LucidType** to Applications.
- **Linux:** `lucidtype_<version>_amd64.deb`. Open it with your software installer, then start **LucidType** from the app menu. The package also sets up what LucidType needs to paste into other apps, so there are no terminal steps.

**Betas** (versions like `0.4.2-beta.1`) are on the [Releases](https://github.com/TeeJS/lucidtype/releases) page too, marked **Pre-release**, with the same four files. They're for trying a fix before it ships; the latest-release link above always points to the last regular release.

On first run a **setup window** walks you through hotkeys, your speech server, your microphone (with a live level bar), your AI, and a test dictation. You can run setup again at any time from the tray menu (Mac: the menu-bar icon).

**Mac permissions:** macOS asks for the microphone on first run. Pasting needs macOS's permission too, and setup walks you through it. If you'd rather not grant it, choose **clipboard only** in setup: LucidType copies the text and you press ⌘V.

**Linux hotkeys:** the first time LucidType starts, KDE shows one **Global Shortcuts Requested** box. Press **OK** to accept the three keys. From then on KDE keeps them; the **Change in KDE's shortcut settings…** button in LucidType's Settings opens KDE's shortcut window for LucidType.

**Linux terminals aren't supported.** Konsole and other terminals paste with Ctrl+Shift+V, not Ctrl+V, and LucidType can't tell a terminal from any other app. Use it in editors, browsers, mail and chat.

## Settings and logs

Everything is set in the Settings window (tray icon → **Settings…**). The file behind it is `config.json`; [`config.example.json`](./config.example.json) lists every field.

| | Windows | Mac | Linux |
| --- | --- | --- | --- |
| Settings | `%APPDATA%\LucidType\config.json`. A portable copy can keep `config.json` next to `lucidtype.exe` instead (**Settings → General → Keep settings**) | `~/Library/Application Support/LucidType/config.json` | `~/.config/lucidtype/config.json` |
| Log | `%LOCALAPPDATA%\lucidtype\debug.log` | `~/Library/Logs/LucidType/debug.log` (also listed in Console.app) | `~/.local/state/lucidtype/debug.log` |

**When something goes wrong, LucidType tells you.** A missing or silent speech server, a microphone problem, a failed paste or a hotkey that couldn't be registered each show a notice, and Settings opens on the tab that fixes it (after your recording is finished, so it never takes the cursor while you're talking). Settings also shows, beside each hotkey, whether it is working.

The log says which step failed (copy, speech server, AI or paste), so read it first when something goes wrong.

To save the raw microphone audio of each recording for troubleshooting, set the `LUCIDTYPE_DEBUG_WAV` environment variable (any value) before starting LucidType. It writes `test.wav` beside the log on Windows, to the Application Support folder on Mac, or to `~/.config/lucidtype` on Linux. Leave it unset for normal use.

## Build from source

Requires Go (see `go.mod` for the version) and a C compiler, because the Fyne UI uses cgo. On Windows put gcc on PATH (for example WinLibs); on Mac, Xcode's command-line tools include one.

**Windows:**

```powershell
go build -ldflags="-H windowsgui -s -w" -o lucidtype.exe
```

`-H windowsgui` hides the console window (it's a tray app), and `-s -w` makes the file smaller. `rsrc_windows_amd64.syso` embeds the icon; the manifest comes from the C toolchain (see [`CLAUDE.md`](./CLAUDE.md)).

The installer is built from that exe with [NSIS 3](https://nsis.sourceforge.io):

```powershell
packaging\windows\build-installer.ps1 -Version 0.4.1
```

That writes an unsigned `build\lucidtype-setup.exe` for testing; the script's header explains `-Sign` for a release.

**Mac** (needs Xcode's command-line tools):

```sh
packaging/mac/build-app.sh            # universal LucidType.app in build/
packaging/mac/build-app.sh --native   # this Mac's architecture only, faster
```

This builds an ad-hoc-signed app that runs on the Mac that built it. Release builds are signed and notarized in CI (`.github/workflows/release-mac.yml`).

**Linux** (Debian/Ubuntu; needs gcc and the development packages listed in `.github/workflows/ci-linux.yml`):

```sh
go build -ldflags="-s -w" -o build/lucidtype .
VERSION=0.4.0 packaging/linux/build-deb.sh build/lucidtype   # build/lucidtype_0.4.0_amd64.deb
```

The `.deb` installs the app-menu entry and the access rule for the virtual keyboard LucidType pastes with. Run from the build folder without installing it, and KDE lists the hotkeys under the terminal's name and pasting may not be allowed.

## Contributing

Issues and pull requests are welcome. [`CLAUDE.md`](./CLAUDE.md) has the design notes and the lessons learned so far (clipboard timing, focus, EDR-friendly input). Read it before changing the paste or hotkey code.

## License

[MIT](./LICENSE) © 2026 Thomas Schmitz
