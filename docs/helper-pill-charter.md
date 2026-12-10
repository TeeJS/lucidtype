# Charter: Helper-pill dictation (third dictation mode)

Status: **awaiting T.J.'s sign-off.** Drafted 2026-12-09 from T.J.'s answers in the room (#505, #509, #512, #514).

## The feature, from T.J.'s side

Pick **Helper pill** as the dictation mode and the Dictate hotkey works like this:

1. **Press the hotkey once.** A small pill appears at the bottom of the screen showing a mic icon, a live level bar, buttons for what to do when you stop, and an X.
2. **Talk as long as you like.** You don't have to hold anything.
3. **Press the same hotkey again.** LucidType pastes the text at your cursor in one go, in the way the pill shows:
    - **Raw:** exactly what you said, as transcribed.
    - **Cleanup:** run through the cleanup prompt (grammar, filler words, paragraphs).
    - **Style:** rewritten as Professional, Concise, Confident or Custom.
4. **Press Esc or click X instead** and the recording is thrown away; nothing is pasted.

## 1. The one thing it must do

Toggle dictation (same hotkey to start and stop) with a small pill showing that it's listening. On stop, paste Raw, Cleanup or Style text **straight into the app you were typing in**, with no review window.

## 2. What would be wrong if it "worked" without this

- **The pill takes keyboard focus.** Then the paste lands in the pill, or nowhere, instead of your app. The pill must never take focus, including when you click its buttons or X.
- **Windows and Mac behave differently.** Both platforms must look and work the same, always (T.J.: "Always for this repo").
- **Other modes change.** Live at pauses, the LucidType window, the Cleanup and Rewrite hotkeys and their review window all stay exactly as they are.

## 3. Off-limits as workarounds

- A 4th hotkey instead of a mode (T.J. chose a mode selector).
- A setting for Esc. Esc always cancels, like the X (T.J., #512/#514).
- A review window in this mode. It pastes directly; review stays on the Cleanup and Rewrite hotkeys.
- Pasting through the clipboard and asking the user to press Ctrl+V, when a normal paste works. (The Mac's existing clipboard-only mode and its Choose Apps notice still apply, as today.)
- Hiding the pill to dodge the focus problem.
- A global keyboard hook, a shell, or a listening socket (EDR rules).

## 4. Deployment target and backup location

- **Targets:** Windows (T.J.'s PC, signed with Azure) and macOS (the MacBook, signed and notarized), from one codebase on `main` of TeeJS/lucidtype. Ships as **v0.3.0**; T.J. reviews the release notes first.
- **Backups:** git covers the code. T.J.'s `config.json` is backed up with a timestamp before the first build that migrates the setting.

## 5. How we know it's done

On **both** Windows and the Mac, with the release build:

1. In Settings → Dictation, choose **Dictation mode: Helper pill**. Press the hotkey: the pill appears and the level bar moves when you talk. The app you were typing in keeps focus: its caret still blinks and typing still goes into it.
2. Talk for 30 seconds or more with pauses, then press the hotkey again. The whole text is pasted into Notepad (Windows) or TextEdit (Mac) in about a second.
3. Repeat with **Cleanup** and then with each of the 4 **Style** choices, picked from the pill before stopping. Each pastes the processed text.
4. Click a pill button during a recording: focus stays in Notepad or TextEdit. Click **X**, and in a second recording press **Esc**: each time nothing is pasted and the pill closes. After the pill closes, Esc works in your app as normal.
5. Switch back to **Live at pauses** and to **LucidType window**: both work exactly as before. The Cleanup and Rewrite hotkeys still open review.
6. The tray menu's **Dictation mode** submenu switches modes, and Settings shows the change.

## Design

**Dictation mode** (Settings → Dictation, plus a tray submenu): **Live at pauses** (today's default), **LucidType window** (today's "Dictate in LucidType" checkbox) or **Helper pill** (new). The old checkbox setting becomes this choice automatically, so nobody's current mode changes.

**Pill:**
- About 260×44 px, bottom centre, just above the taskbar or Dock, always on top, and never takes focus.
- Shows: mic icon, live level bar, `Raw | Cleanup | Style▾`, X.
- The `Style▾` menu lists Professional, Concise, Confident and Custom.
- The default comes from Settings ("When you stop: Raw / Cleanup / Style + which style"). A click on the pill changes it for this recording only.
- After you stop, the pill shows "Working…" while Cleanup or Style runs, then closes. If the AI fails, the raw text is pasted and the pill shows the error for a few seconds, so nothing you said is lost. *PROPOSED, needs T.J.:* this fallback.

**Esc:** while the pill is showing, Esc cancels the recording and throws it away, the same as X. LucidType holds Esc only while recording, so at any other time Esc reaches your app as usual. It isn't configurable.

**Speed:** chunks are transcribed in the background while you talk (one at a time, in order, the same as Live mode), so stopping only waits for the last chunk plus the AI step.

**Paste:** one paste at the end, through the same paste-at-cursor path as today (Windows `sendCtrlV`; Mac Choose Apps, with the clipboard-only fallback and notice).

## Who builds what

| Part | Owner |
|---|---|
| Mode setting + migration, tray submenu, Settings controls | Claude (shared code) |
| Toggle flow: background transcription, assembling the text, Raw/Cleanup/Style, single paste | Claude (shared code) |
| Pill UI (Fyne), level bar (reuses the setup meter) | Claude (shared code) |
| "Never take focus": Windows `WS_EX_NOACTIVATE` + `WS_EX_TOPMOST`, no taskbar button | Claude (Windows) |
| "Never take focus": macOS non-activating floating panel | Mac agent |
| Review of every diff | RosieOMP |
| Live test on Windows and on the Mac | T.J. (the final check only) |

Code is only the toggle and paste plumbing. The text work (cleanup, styles) is the same AI call that Cleanup and Rewrite already use, with the prompts in config.

## Plan (one sign-off covers all of it)

1. **Prove the focus risk first, on both platforms:** a test pill over Notepad and TextEdit, with clicks on its buttons. If either platform can't do it, stop and bring options to T.J. before building more.
2. Mode setting + migration + tray submenu + Settings controls.
3. Toggle flow with background transcription and the single paste (Raw).
4. Cleanup and Style on stop, plus the AI-failure fallback.
5. Pill UI, wired to all of the above; Mac panel seam.
6. Claude and the Mac agent run the checks above on test copies; RosieOMP reviews; then a signed beta of each platform goes to T.J. for the live test.
7. After T.J.'s OK: release notes for his review, then the v0.3.0 release (Windows signed locally; Mac through CI).
