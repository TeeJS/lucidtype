# LucidType for Linux: charter

Status: **DRAFT, awaiting T.J.'s sign-off.** Anything marked **PROPOSED** is not decided until he says so.

## 1. The one thing it must do
On T.J.'s Linux machine, LucidType does what it does on Windows and Mac. The same three hotkeys:

- **Dictate:** speak, and the text lands at the cursor in any app.
- **Cleanup:** select text in any app, press the hotkey, review the result, Apply, and it replaces the selection in place.
- **Rewrite:** same as Cleanup, with the review window's style picker.

Plus the four dictation modes and the recording bar that v0.3.0 has on Windows and Mac.

## 2. What would be wrong if it "worked" without it
**Paste-over in any app, from a global hotkey, on Wayland.** A Linux build that only works under X11, or only puts text on the clipboard for you to paste, or needs its hotkey pressed while its own window has focus, is not LucidType.

## 3. Off-limits as workarounds

- "Copy to clipboard, you paste it" as the normal flow. (It stays only as the fallback when typing is blocked, and says so, as on the Mac.)
- Running LucidType as root, making `/dev/uinput` world-writable, or adding the user to the whole `input` group.
- Asking users to type terminal commands to set it up. Installing the `.deb` is the only step.
- Shelling out to helper programs (`wl-copy`, `ydotool`, `xdotool`, Python) for core work. Everything runs inside LucidType, the same as the Windows and Mac builds.
- Any change to how Windows or Mac behave. Both keep passing their tests.

## 4. Deployment target and backup

- **Target:** a `.deb` attached to the TeeJS/lucidtype GitHub release, built in GitHub Actions on a GitHub Ubuntu runner (the repo is public now, so those minutes are free).
- **Supported desktop:** KDE Plasma on Wayland (T.J.'s machine: Ubuntu 26.04, Plasma 6.6). **PROPOSED (D1)**
- **Backup:** git (all work on branches and PRs); branch SHAs go to `D:\Github\_backups` before deletion.

## 5. How we verify it's done

- On T.J.'s Linux machine, all three hotkeys work in Kate, Firefox and a terminal-free app of his choice. The selection is replaced in place and its trailing newline is kept.
- All four dictation modes work. The recording bar appears, doesn't steal focus, and X cancels.
- If the hotkey or typing permission is missing, LucidType says exactly what to do in plain words, never fails silently.
- The installed `.deb` starts from the app menu with no terminal step, and survives a log-out/log-in with its hotkeys intact.
- CI builds and tests Windows, Mac and Linux on every PR.
- T.J. runs a written self-test checklist (in the Needs-you tray). No agent drives his screen.

## How it's built
About 70% carries over unchanged: every window (already Fyne), Whisper, every AI option, config, the diff, the noise gate. Linux pieces sit behind Go build tags (`*_linux.go`), the same way the Mac port did. The inventory is 64 functions across about 15 files.

| Piece | Linux approach | Proven where |
|---|---|---|
| Global hotkeys | XDG GlobalShortcuts portal over D-Bus (godbus), press AND release events | Bedrock on this machine (KDE) |
| App identity | Register with the portal as `lucidtype` before binding keys, so KDE never files our keys under the launching app | Portal docs; **not yet tested** (this is the bug behind Bedrock's stray "git-updater" entry) |
| Typing Ctrl+V / Ctrl+C | A virtual keyboard through `/dev/uinput`, inside LucidType (pure Go), allowed for the logged-in user by a udev rule the `.deb` installs | Bedrock (Ctrl+V only) |
| Clipboard | golang.design/x/clipboard (native Wayland, falls back to X11) | **not yet tested** |
| Copy the selection | Clear the clipboard → Ctrl+C → wait for new text (replaces Windows' clipboard sequence number). Never pastes stale text. | **not yet tested** |
| Back to the source app | Closing our review window hands focus back. Wayland doesn't let an app pick a window to focus. | **not yet tested** |
| Mic | miniaudio (malgo, already used on the Mac) through PipeWire's PulseAudio layer | Mac uses the same library |
| Recording bar | Fyne window, no focus, placed at the bottom centre. Wayland may not let an app place its own window. | **not yet tested** |
| Tray | fyne.io/systray (already used), KDE tray | KDE tray present |
| Notices | Desktop notifications over D-Bus | standard |
| Settings, logs | `~/.config/lucidtype`, `~/.local/state/lucidtype` | standard |
| One copy running | a file lock | standard |

## Decisions for T.J.

- **D1. Scope: KDE Plasma on Wayland, your machine, is what we promise.** GNOME and X11 should mostly work too, but we won't test or promise them. **Recommend yes.** Saying "all Linux desktops" would triple the testing and still fail on desktops without the hotkey portal.
- **D2. Changing a hotkey on Linux is done in KDE's System Settings.** KDE takes an app's proposed key only the first time; after that only System Settings can change it (Bedrock proved this). So LucidType's Settings shows the current key and a button that opens KDE's Shortcuts page, instead of the record-a-key box. **Recommend yes.** The alternative (try to change it live) would look like it worked and silently not.
- **D3. Typing permission: the `.deb` installs a udev rule that lets the logged-in user use the virtual keyboard.** Same as Bedrock. **Recommend yes.** The alternative is KDE's "remote control" permission, which pops up an "allow this app to control your computer?" box. We'll test it in the spike and come back if it turns out better.
- **D4. Package: `.deb` only for now.** AppImage and Flatpak can't install the udev rule, so typing wouldn't work out of the box. **Recommend yes.**
- **D5. Version: v0.4.0**, with your notes review as always.

## Order of work
1. **Spikes (one evening, on your Linux machine), run by the Linux agent with nobody at the screen.** Four small throwaway programs: (a) hotkey press and release through the portal, with the app-identity registration; (b) virtual-keyboard Ctrl+C and Ctrl+V plus clipboard read into a background app; (c) a no-focus recording bar placed at the bottom; (d) focus returning to the source app when our window closes. Any that fail come back to you with options before anything real is built.
2. **Phase 1, dictation:** hotkeys, typing, mic, tray, notices, settings paths, the `.deb`, CI.
3. **Phase 2, Cleanup and Rewrite:** copy-selection and focus return.
4. **Phase 3, hands-free and the recording bar.**
5. **Release:** your self-test checklist, release notes for your review, then v0.4.0.

Each phase is usable on its own.

## Who does what

- **Claude:** all code, CI and release notes. Every PR is reviewed by another agent.
- **Linux agent:** spikes and builds on your Linux machine, without touching your screen or keyboard.
- **T.J. (hands needed):**
  - **Once, before the spikes:** install Go and the build packages on the Linux machine, one `sudo apt install` line we'll give you (Go 1.26.3 or newer, plus the GL, X11 and keyboard developer packages; no audio packages needed).
  - **At release:** the self-test checklist and the release-notes review.
- **CI:** a GitHub Ubuntu runner builds and tests the `.deb`. It can't test the mic, hotkeys or pasting; your checklist covers those.

Housekeeping: CLAUDE.md's "Cross-platform (Windows only)" non-goal is removed when this charter is approved.
