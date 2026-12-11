# LucidType for Linux: charter

Status: **Approved in principle by T.J. 2026-12-10 (room #1286, "yes to all": D1-D7 as recommended).** The changes below came after that approval; nothing is built until they're settled.

**Changes since #1286:**

- *Directed by T.J. (#1264, take users to the setting):* §3 rule; §5, D2 and D7 messages come with a button that opens KDE's shortcut editor or fixes the problem; D3's "Fix typing access" button (password prompt).
- *Safety correction after the 2026-12-10 incident:* the agents' hidden test session is dropped; its checks move into the one kit T.J. runs himself (step 2).
- *Open, needs T.J.'s decision once the facts are in:* (1) how the kit registers and removes test hotkeys without leaving anything in KDE (step 2; unresolved prerequisite, no kit is built until it's settled); (2) which screen the recording bar opens on, since v0.3.0 uses the focused window's screen and Wayland doesn't say which window is focused.

Reviewed by OPUS, Astra, Linux and Mac (room #1231-#1241, #1305-#1332).


## 1. The one thing it must do
On T.J.'s Linux machine, LucidType does what it does on Windows and Mac. The same three hotkeys:

- **Dictate:** speak, and the text lands at the cursor.
- **Cleanup:** select text, press the hotkey, review the result, Apply, and it replaces the selection in place.
- **Rewrite:** same as Cleanup, with the review window's style picker.

Plus the four dictation modes and the recording bar that v0.3.0 has on Windows and Mac. These work in ordinary apps (editors, browsers, mail, chat). Terminals are the exception, and that's new on Linux (see D6).

## 2. What would be wrong if it "worked" without it
**Paste-over from a global hotkey, on Wayland.** A Linux build that only works under X11, or only puts text on the clipboard for you to paste, or needs its own window focused for the hotkey, is not LucidType.

## 3. Off-limits as workarounds
- Telling users where to find a setting. LucidType opens the exact page for them, every time (T.J.'s rule for both repos, 2026-12-10).
- "Copy to clipboard, you paste it" as the normal flow. It stays only as the fallback when typing is blocked, and LucidType says so, as on the Mac.
- Running LucidType as root, making `/dev/uinput` world-writable, or adding the user to the whole `input` group.
- Asking users to type terminal commands to set it up. Installing the `.deb` is the only step. (T.J.'s one-time build setup in step 1 is developer setup, not product setup.)
- Shelling out to helper programs (`wl-copy`, `ydotool`, `xdotool`, Python) for core work. Everything runs inside LucidType, as on Windows and Mac.
- Any change to how Windows or Mac behave. Both keep passing their tests.
- Running test code that types keys or registers shortcuts on T.J.'s own desktop session without him.

## 4. Deployment target and backup
- **Target:** a `.deb` attached to the TeeJS/lucidtype GitHub release, built in GitHub Actions on a GitHub Ubuntu runner. The repo is public, so those minutes are free.
- **Supported desktop:** KDE Plasma on Wayland, T.J.'s machine (Ubuntu 26.04, Plasma 6.6). See D1.
- **Backup:** git (all work on branches and PRs); branch SHAs go to `D:\Github\_backups` before deletion.

## 5. How we verify it's done
- On T.J.'s Linux machine, all three hotkeys work in Kate, Firefox and one more ordinary app of his choice. The selection is replaced in place, and its trailing newline is kept.
- All four dictation modes work. The recording bar appears, doesn't steal focus, and X cancels.
- When something is missing (a hotkey with no key assigned, no typing permission, no microphone), LucidType says what's wrong in plain words and offers the button that fixes it or opens the exact setting. It never fails silently.
- The installed `.deb` starts from the app menu with no terminal step. Hotkeys and typing still work after a log-out/log-in and after a reboot.
- CI builds and tests the Linux version on every PR (new work: today the repo only has the Mac release workflow).
- T.J. runs a written self-test checklist from his Needs-you tray. No agent drives his screen.

## How it's built
About 80% of the code carries over unchanged: every window (already Fyne), Whisper, every AI option, config, the diff, the noise gate. Linux pieces sit behind Go build tags (`*_linux.go`), as on the Mac. The inventory is 64 functions across about 15 files.

| Piece | Linux approach | Status |
|---|---|---|
| Global hotkeys | XDG GlobalShortcuts portal over D-Bus, using both press and release. LucidType shows the key KDE actually bound. | Proven by Bedrock on this machine |
| App identity | On LucidType's own D-Bus connection, before any portal call on it, register a fixed id (reverse-DNS, e.g. `io.github.TeeJS.LucidType`) with the portal (`Registry.Register`). It matches the installed `.desktop` file. Re-register if the portal restarts. | **To test.** Motivated by Bedrock's stray "git-updater" entry, whose cause is still unproven. |
| Typing Ctrl+V / Ctrl+C | A virtual keyboard through `/dev/uinput`, inside LucidType. Ctrl+C waits until you let go of the hotkey's own keys (otherwise it goes out as Ctrl+Shift+C). | Ctrl+V proven by Bedrock. Ctrl+C **to test.** |
| Typing permission | A udev rule in the `.deb` gives the logged-in user access (KDE's `uaccess`). This also lets any program running as that user type, the same as Bedrock today. | **To test** after log-out and reboot. Bedrock has seen the access vanish. |
| Clipboard | golang.design/x/clipboard v0.11.0: uses Wayland's clipboard protocol when the desktop offers it, otherwise X11. | **To test** |
| Copy the selection | Clear the clipboard, Ctrl+C, wait for new text. If nothing new arrives, stop and paste nothing. Also look at Linux's "selected text" buffer, but it can be stale or come from another app, so it only replaces Ctrl+C if testing proves it is fresh. | **To test** (empty, repeated and whitespace-only selections) |
| Back to the source app | Hypothesis: closing our review window returns focus to the app you came from. KDE decides that, not us. | **To test** |
| Mic | miniaudio (malgo, already used on the Mac) through PipeWire's PulseAudio layer. No microphone found → the same plain notice as on Windows and Mac. | Mac uses the same library |
| Mic volume slider | Hidden on Linux at first (setting it needs PulseAudio calls we haven't built). | Proposed |
| Recording bar | A Fyne window that never takes focus, placed at the bottom centre of the screen you're working on (v0.3.0 uses the focused window's screen; Wayland doesn't tell apps which window is focused, so how to pick the screen is to test). Try both Wayland and XWayland, plus dragging, rounded corners and display scaling. | **To test.** Wayland may not let an app place or drag its own window. If the bar can't match Windows/Mac, that comes back to you. |
| Tray | fyne.io/systray (already used); KDE's tray | KDE tray present |
| Notices | Desktop notifications over D-Bus | Standard |
| Settings, logs | `~/.config/lucidtype`, `~/.local/state/lucidtype` | Standard |
| One copy running | A file lock | Standard |

**New third-party Go modules (your sign-off covers these):**
- `github.com/godbus/dbus/v5` for the portal and notifications.
- `golang.design/x/clipboard` v0.11.0.
- A uinput library (`github.com/bendahl/uinput`, MIT), or our own small equivalent if its review fails.

**The `.deb` installs:**
- The program.
- A `.desktop` file (app-menu entry, and LucidType's identity for the portal).
- The icon.
- The udev rule.

## Decisions for T.J.
- **D1. Scope: KDE Plasma on Wayland (your machine) is what we promise.** Other desktops (GNOME, X11) use different paths and are not tested or promised. **Recommend yes.** Promising "all Linux" would multiply the testing and still fail on desktops without the hotkey portal.
- **D2. Hotkeys are set through KDE, not LucidType's record-a-key box.** KDE accepts an app's proposed key only the first time; after that the desktop owns it. So on Linux, Settings and the setup wizard both show the key KDE bound, and a button that opens KDE's shortcut editor for you, at LucidType's entry if KDE allows. Two ways to open it, to be tested: the portal's own "configure shortcuts" request, or KDE's Shortcuts settings page. Written directions are never the fallback. The first launch shows KDE's "Global Shortcuts Requested" box once; setup tells you to expect it. **Recommend yes.** The alternative would look like it worked and silently not.
- **D3. Typing permission comes from a udev rule in the `.deb`**, the same way as Bedrock. **Recommend yes.** It's only final once testing shows the access survives log-out and reboot. If typing is blocked, LucidType doesn't just say so: it offers a button that fixes it (an admin password prompt that applies the rule) or, if that can't work, the case comes back to you before release. The other route, KDE's "remote control" permission, asks "allow this app to control the computer?" and has its own session rules. We'll try it and report.
- **D4. Package: `.deb` only for now.** AppImage and Flatpak can't install the udev rule, so typing would need separate setup. **Recommend yes.**
- **D5. Version: v0.4.0**, with your notes review as always.
- **D6. Terminals are not supported (new on Linux).** On Windows and Mac, terminals accept the paste we send. Linux terminals (Konsole and others) paste with Ctrl+Shift+V instead, and Ctrl+C there stops the running command, so Cleanup could kill what you're running. On Wayland LucidType can't tell a terminal from other apps. The rule is: don't use LucidType in terminals. Setup and the README say so. **Recommend yes.**
- **D7. Ctrl+\` clash with Bedrock Panel.** Both apps default to Ctrl+\` for dictation, and on KDE only one can have it. The other gets no key and silently does nothing (today's missing key looked the same, though its cause is still unproven). Proposal: LucidType keeps the same default keys as on Windows and Mac, and when KDE gives one of its hotkeys no key, LucidType shows it in red with "no key assigned" and an **Open KDE shortcuts** button (the same opener as D2), in Settings and in the tray. On your machine Bedrock already has Ctrl+\`, so you'd give LucidType's dictation another key in KDE (or move Bedrock's). **Recommend yes.**

## Order of work
1. **Your one-time setup (5 min):** install Go and the build packages on the Linux machine, with this one line in a terminal: `sudo apt install -y golang-1.26-go libgl-dev libx11-dev libxrandr-dev libxxf86vm-dev libxi-dev libxcursor-dev libxinerama-dev libxkbcommon-dev`. That's Go 1.26.3 or newer, plus the GL, X11 and keyboard developer packages. The default audio build needs no extra audio developer packages, but the normal sound libraries must be present (they are on your machine).
2. **Spikes: one test kit you run yourself (about 10-15 min, when it suits you).** It runs in your own session, only while you run it; no agent touches the machine during the run. You start it from the app menu. It walks you through each check with on-screen prompts and records the results itself, so you never copy anything back. It covers every check the agents can't do safely:
    - **Hotkeys and app identity:** registers the test identity (`Registry.Register`) and three test hotkeys with KDE. You click OK once in KDE's "Global Shortcuts Requested" box; the kit expects it and says so first. The kit shows which keys KDE actually bound (because of D7, dictation's Ctrl+\` may come back with no key while Bedrock has it). Then you press each hotkey that has a key, and the kit records the press and the release.
    - **Opening KDE's shortcut editor:** the kit tries to open it at the test identity's entry, and you confirm what opened.
    - **Clipboard:** write and read text, and read the "selected text" buffer.
    - **Typing:** Ctrl+C and Ctrl+V through the virtual keyboard into a text box the kit opens, with the hotkey held, and checks that the access is there.
    - **Recording bar:** shows a test bar at the bottom centre; the kit records whether the text box kept focus, then you drag the bar.
    - **Focus return:** the kit opens and closes a window, then records which window has focus.
    - **What the kit leaves behind: unresolved prerequisite.** Registering hotkeys creates an entry in KDE's shortcut settings, and nothing has yet proven a supported way to remove it. The kit uses a separate test identity (e.g. `io.github.TeeJS.LucidType.Test`), never LucidType's real one: KDE honours an app's proposed keys only on its first registration, so the kit must not use up the real app's. The kit is not built until a supported removal is proven, or T.J. accepts a leftover test entry.
        Either way the kit lists, at the end, every piece of state it created (KDE entry, keys bound, its `.desktop` file), never edits KDE's files, and leaves any existing binding (Bedrock's included) untouched.

    A sealed test session (agents testing in a hidden KDE session) was tried once on 2026-12-10 and dropped: KDE's portal has no shortcuts support there, and the test's crashes showed up as crash notices on your desktop. Don't retry it.

    Anything that fails comes back to you with options before real code is built.
3. **Phase 1, dictation:** hotkeys, typing, mic, tray, notices, settings paths, the `.deb`, and a Linux CI build.
4. **Phase 2, Cleanup and Rewrite:** copy-selection and focus return.
5. **Phase 3, hands-free and the recording bar.**
6. **Release:** your self-test checklist, release notes for your review, then v0.4.0.

Each phase is usable on its own.

## Who does what
- **Claude:** all code, CI and release notes. Every PR is reviewed by another agent.
- **Linux agent:** builds, runs unit tests, and reads results on the Linux machine. It never drives your screen or keyboard.
- **T.J. (hands needed):** the one-time `sudo apt install` line, the test kit (10-15 minutes), the self-test checklist at release, and the release-notes review.
- **CI:** a GitHub Ubuntu runner builds and tests the Linux version on every PR. It can't test the mic, hotkeys or pasting; your checklist covers those.

Housekeeping: CLAUDE.md's "Cross-platform (Windows only)" non-goal is removed when this charter is approved.
