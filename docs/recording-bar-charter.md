# Charter: Hands-free dictation with the recording bar

Status: **approved by T.J. 2026-12-09 (#529), including A, B and C.** Drafted 2026-12-09 from T.J.'s answers in the room (#505, #509, #512, #514).

Renamed 2026-12-10: the "helper pill" is now the **recording bar** (T.J. #731, #736). The mode was split into **Hands-free – raw** and **Hands-free – polished** (T.J. #625, #639), and the bar can be dragged (T.J. #659), with "Reset recording bar position" in the tray menu to put it back (T.J. #718). In polished mode the bar remembers your last Cleanup/Style pick (T.J. #750, #757).

## The feature, from T.J.'s side

Pick **Hands-free – raw** or **Hands-free – polished** as the dictation mode and the Dictate hotkey works like this:

1. **Press the hotkey once.** A small recording bar appears at the bottom of the screen showing a mic icon, a live level bar, buttons for what to do when you stop, and an X.
2. **Talk as long as you like.** You don't have to hold anything.
3. **Press the same hotkey again.** LucidType pastes the text at your cursor in one go, in the way the recording bar shows:
    - **Raw:** exactly what you said, as transcribed.
    - **Cleanup:** run through the cleanup prompt (grammar, filler words, paragraphs).
    - **Style:** rewritten as Professional, Concise, Confident or Custom.
4. **Press Esc or click X instead** and the recording is thrown away; nothing is pasted.

## 1. The one thing it must do

Toggle dictation (same hotkey to start and stop) with a small recording bar showing that it's listening. On stop, paste Raw, Cleanup or Style text **straight into the app you were typing in**, with no review window.

## 2. What would be wrong if it "worked" without this

- **The recording bar takes keyboard focus.** Then the paste lands in the recording bar, or nowhere, instead of your app. The recording bar must never take focus, including when you click its buttons or X.
- **Windows and Mac behave differently.** Both platforms must look and work the same, always (T.J.: "Always for this repo").
- **Other modes change.** Live at pauses, the LucidType window, the Cleanup and Rewrite hotkeys and their review window all stay exactly as they are.

## 3. Off-limits as workarounds

- A 4th hotkey instead of a mode (T.J. chose a mode selector).
- A setting for Esc. Esc always cancels, like the X (T.J., #512/#514).
- A review window in this mode. It pastes directly; review stays on the Cleanup and Rewrite hotkeys.
- Pasting through the clipboard and asking the user to press Ctrl+V, when a normal paste works. (The Mac's existing clipboard-only mode and its Choose Apps notice still apply, as today.)
- Hiding the recording bar to dodge the focus problem.
- A global keyboard hook, a shell, or a listening socket (EDR rules).

## 4. Deployment target and backup location

- **Targets:** Windows (T.J.'s PC, signed with Azure) and macOS (the MacBook, signed and notarized), from one codebase on `main` of TeeJS/lucidtype. Ships as **v0.3.0**; T.J. reviews the release notes first.
- **Backups:** git covers the code. T.J.'s `config.json` is backed up with a timestamp before the first build that migrates the setting.

## 5. How we know it's done

On **both** Windows and the Mac, with the release build:

1. In Settings → Dictation, choose **Dictation mode: Hands-free – raw** (or **Hands-free – polished**). Press the hotkey: the recording bar appears showing the 'When you stop' choice set in Settings, and the level bar moves when you talk. The app you were typing in keeps focus: its caret still blinks and typing still goes into it.
2. Talk for 30 seconds or more with pauses, then press the hotkey again. The whole text is pasted into Notepad (Windows) or TextEdit (Mac): in about a second for Raw, and within a few seconds for Cleanup and Style.
3. Repeat with **Cleanup** and then with each of the 4 **Style** choices, picked from the recording bar before stopping. Each pastes the processed text.
4. Click a recording-bar button during a recording: focus stays in Notepad or TextEdit. Click **X**, and in a second recording press **Esc**: each time nothing is pasted and the recording bar closes. After the recording bar closes, Esc works in your app as normal.
5. Switch back to **Live at pauses** and to **LucidType window**: both work exactly as before. The Cleanup and Rewrite hotkeys still open review.
6. With two monitors, the recording bar appears on the screen of the app you're typing in.
7. Pressing the hotkey while the recording bar shows "Working…" or an error does nothing.
8. A silent recording pastes nothing. With the AI server switched off, Cleanup pastes the raw text and the recording bar shows the error. With the speech server stopped mid-recording, the recording bar shows the error and the text transcribed before the failure is pasted as Raw.

## Design

**Dictation mode** (Settings → Dictation): **Live at pauses** (today's default), **LucidType window** (today's "Dictate in LucidType" checkbox) or **Hands-free – raw** / **Hands-free – polished** (new). The old checkbox setting becomes this choice automatically, so nobody's current mode changes. The old `dictate_in_window` field keeps being read for older configs (with a unit test).

*Approved (C):* a **Dictation mode** submenu in the tray menu as well, so switching takes one right-click instead of opening Settings.

**Recording bar:**

- About 260×44 px, bottom centre of the visible area (above the taskbar, clear of the Dock wherever it sits) on the screen that has the active window, always on top, and never takes focus.
- Shows: mic icon, live level bar, `Raw | Cleanup | Style▾`, X.
- The `Style▾` menu lists Professional, Concise, Confident and Custom. Custom is greyed out until a custom prompt is set in Settings → Rewrite.
- Hands-free – raw always starts on Raw. Hands-free – polished starts on the Settings choice ("When you stop: Cleanup / Style + which style"). In polished, a Cleanup or Style click on the recording bar is saved as that choice for next time (T.J. #750, #757); Raw, and any click in raw mode, is for this recording only.
- The level bar uses the recording's own sound levels, so no second microphone stream is opened.
- After you stop, the recording bar shows "Working…" while Cleanup or Style runs, then closes. Pressing the hotkey during "Working…" or while an error is showing is ignored, so a second recording can't start on top of it. If the AI fails or times out (long recordings included), the raw text is pasted and the recording bar shows the error for a few seconds, so nothing you said is lost. *Approved (A).*

**Esc:** while the recording bar is showing, Esc cancels the recording and throws it away, the same as X. LucidType holds Esc only while the recording bar is showing (recording, "Working…" or a message), so at any other time Esc reaches your app as usual. Esc or X cancels at any time, including "Working…" (T.J., #574). It isn't configurable. (Windows: Esc registered on its own, with no modifier, and released on stop or cancel. Mac: a temporary Carbon hotkey, the same way.)

**Speed:** chunks are transcribed in the background while you talk (one at a time, in order, the same as Live mode), so stopping only waits for the last chunk plus the AI step.

**Paste:** one paste at the end, into the app that has the cursor **when you stop** (not the one in front when you started). It goes through the same paste-at-cursor path as today (Windows `sendCtrlV`; Mac Choose Apps, with the clipboard-only fallback and notice). If that app is LucidType itself, the text goes in directly, as setup's Try-it box already does.

*Approved (B):* **Speech server fails mid-recording:** the recording bar shows "Speech server stopped responding; the rest wasn't transcribed" at once. When you stop, the text transcribed so far is pasted as Raw (no AI step), so what did get through isn't lost. If nothing was transcribed, nothing is pasted. 

**Nothing said:** if the recording is silent or contains only a known Whisper hallucination, the recording bar closes, nothing is pasted, and no AI call is made.

## Who builds what

| Part | Owner |
|---|---|
| Mode setting + migration, Settings controls (and the tray submenu, if approved) | Claude (shared code) |
| Toggle flow: background transcription, assembling the text, Raw/Cleanup/Style, single paste | Claude (shared code) |
| Recording bar UI (Fyne), level bar (reuses the setup meter) | Claude (shared code) |
| "Never take focus": Windows `WS_EX_NOACTIVATE` + `WS_EX_TOPMOST`, no taskbar button | Claude (Windows) |
| "Never take focus": macOS non-activating floating panel | Mac agent |
| Review of every diff | RosieOMP |
| Live test on Windows and on the Mac | T.J. (the final check only) |

Code is only the toggle and paste plumbing. The text work (cleanup, styles) is the same AI call that Cleanup and Rewrite already use, with the prompts in config.

## Plan (one sign-off covers all of it)

1. **Prove the focus risk first, on both platforms:** a test recording bar over Notepad and TextEdit, with clicks on its buttons.
    - Windows: add `WS_EX_NOACTIVATE` to the Fyne window.
    - Mac: Fyne makes a plain macOS window, which takes focus when clicked. The Mac agent tries (a) turning it into a non-activating panel that can't take keyboard focus; then (b) a small native Mac panel for the recording bar only, drawn to match the Fyne recording bar exactly, with the same look and behaviour.
    - If neither works on a platform, stop and bring options to T.J. before building more.
2. Mode setting + migration + Settings controls (+ the tray submenu if approved).
3. Toggle flow with background transcription and the single paste (Raw).
4. Cleanup and Style on stop, plus the AI-failure fallback.
5. Recording bar UI, wired to all of the above; Mac panel seam.
6. Claude and the Mac agent run the checks above on test copies; RosieOMP reviews; then a signed beta of each platform goes to T.J. for the live test.
7. After T.J.'s OK: release notes for his review, then the v0.3.0 release (Windows signed locally; Mac through CI).
