# LucidType v0.2.0

**LucidType now runs on the Mac too**, and it has a first-run setup that walks you through everything.

## New

- **Mac version** (macOS 14 or later, Apple silicon and Intel). The same three hotkeys: dictate, clean up and rewrite. On macOS 26 or later it can use Apple's built-in speech recognition, so you don't need a speech server.
- **First-run setup window** on Windows and Mac, in 5 short steps:
  1. **Hotkeys:** shows your hotkeys. To change one, press Change and type the keys you want.
  2. **Speech-to-text server:** enter your server and press Check to test it. No server yet? There's a link to download TTS-STT for Windows.
  3. **Microphone:** pick your microphone and watch a live level bar while you talk.
  4. **AI:** pick Claude, ChatGPT, GitHub Copilot or your own AI server. For the three plans you already pay for, setup shows step-by-step install instructions with a Copy button.
  5. **Try it:** dictate into a test box before you start.

  You can run setup again at any time from the tray menu.
- **Cleanup splits long text into paragraphs.**
- **Codex model picker:** with ChatGPT/Codex as your AI, pick from the models your account allows.
- **Tray menu shows the version** you're running.
- **Settings → Speech-to-text server** shows which engine you're connected to (Whisper, Parakeet, …).

## Changed

- **New look.** Every window was rebuilt (Settings, review and dictation), and it looks the same on Windows and Mac.
- **Hotkey changes take effect when you press Save.** No restart needed.
- **Claude as your AI is faster:** about 2 seconds per cleanup, down from about 7.
- **New installs start with the AI fields blank.** You choose your AI in setup. Existing settings aren't changed.

## Fixed

- A stray "c" could be typed when you let go of the hotkey quickly.
- Review-window buttons could slide off-screen when a long error message appeared.
- Starting LucidType a second time now says it's already running, instead of running a second copy that fights the first one over hotkeys.

## Mac notes

- On first run, macOS asks to use the microphone.
- Pasting needs macOS's permission, and setup walks you through it. On macOS 27.3 and later that's **Choose Apps**: add the apps you dictate into and set each one to **At Any Time**. Setup's **Add apps…** button opens that page.
- If you'd rather not grant that, choose **clipboard only** in setup. LucidType copies the text and you press ⌘V.

## Download

- **Windows:** `lucidtype.exe` (signed). Put it in its own folder and run it.
- **Mac:** `LucidType-0.2.0-macOS.zip` (signed and notarized by Apple). Unzip it and move LucidType to Applications.
