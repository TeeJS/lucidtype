# LucidType v0.3.0

**New: hands-free dictation.** Press the hotkey once, talk as long as you like, press it again, and the text lands at your cursor. You don't have to hold anything down.

## New

- **Two hands-free dictation modes** (Windows and Mac). In Settings → Dictation, set **Dictation mode** to:
  - **Hands-free – raw:** pastes exactly what you said.
  - **Hands-free – polished:** cleans up or restyles it first.

  Then:
  1. **Press the Dictate hotkey once.** A small recording bar with a blue outline appears at the bottom of the screen you're working on (or wherever you last moved it), with a mic icon, a live level meter, **Raw | Cleanup | Style▾** and an **X**.
  2. **Talk.** Pauses are fine. LucidType transcribes as you go, so stopping is quick.
  3. **Press the hotkey again.** The whole text is pasted at your cursor in one go, in the way the recording bar shows. It starts on your mode's choice, and a click changes it for that recording only:
     - **Raw:** exactly what you said.
     - **Cleanup:** grammar, punctuation and filler words fixed first.
     - **Style:** rewritten as Professional, Concise, Confident or Custom.
  4. **Changed your mind?** Press **Esc** or click **X** at any time, even while the recording bar is working. The recording is thrown away and nothing is pasted.

  The recording bar never takes the cursor away from your app, even when you click its buttons, so the text goes where you were typing. There's no review window in these modes; the Cleanup and Rewrite hotkeys still give you one.
- **Move the recording bar.** If it's covering something, drag it by the **⋮** handle at its left end. It opens in that spot next time, on whichever screen you're typing on. To put it back at the bottom centre, right-click the tray icon (Mac: click the menu-bar icon) → **Reset recording bar position**.
- **"When you stop" setting.** For **Hands-free – polished**, choose Cleanup or a Style in Settings → Dictation. The recording bar starts on it every time. **Hands-free – raw** always starts on Raw.
- **Dictation mode in the tray menu.** Right-click the tray icon (Mac: click the menu-bar icon) → **Dictation mode** to switch between **Live at pauses**, **LucidType window**, **Hands-free – raw** and **Hands-free – polished** without opening Settings.

## Changed

- **Settings → Dictation has a Dictation mode choice.** The old "Dictate in LucidType" checkbox is now the **LucidType window** mode. Your current mode carries over, so nothing changes until you pick a hands-free mode.

## If something goes wrong, you don't lose what you said

- **The AI step fails or takes too long:** the raw text is pasted and the recording bar shows the error for a few seconds.
- **The speech server stops mid-recording:** the recording bar says so straight away. When you stop, what was transcribed before that is pasted as Raw.
- **No speech server is set up yet:** the recording bar says so and points you to Settings → Dictation.
- **Nothing was said:** the recording bar closes and nothing is pasted.
- **Custom** is greyed out on the recording bar until you set a custom prompt in Settings → Rewrite.
- Pressing the hotkey while the recording bar shows "Working…" or an error does nothing, so a second recording can't start on top of the first.

## Download

- **Windows:** `lucidtype.exe` (signed). Replace your old one and run it.
- **Mac:** `LucidType-0.3.0-macOS.zip` (signed and notarized by Apple). Unzip it and move LucidType to Applications.
