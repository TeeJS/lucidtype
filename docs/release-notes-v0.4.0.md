# LucidType v0.4.0

**New: LucidType for Linux.** Dictation, Clean up and Rewrite now run on Linux, with the same hotkeys and the same recording bar as on Windows and Mac.

## New

- **A Linux version**, as a `.deb` package. It is built for and tested on **Kubuntu (KDE Plasma on Wayland)**. Other desktops haven't been tested yet.
- **The same three hotkeys:** **Ctrl+Space** to dictate, **Ctrl+Shift+Space** to clean up selected text, **Alt+Shift+Space** to rewrite it.
- **The recording bar** opens at the bottom centre of your main screen, just above the panel. It never takes the cursor away from the app you're typing in, and you can drag it by its **⋮** handle.
- **Clean up and Rewrite read your selected text directly.** Select text, press the hotkey, and the review window opens. Nothing is copied by a keystroke, so it works even while your fingers are still on the hotkey.

## How Linux differs

- **KDE keeps the hotkeys.** The first time LucidType starts, KDE shows one **Global Shortcuts Requested** box. Press **OK** to accept the three keys. After that the keys belong to KDE: LucidType's Settings shows the key KDE has set for each hotkey, with a **Change in KDE's shortcut settings…** button that opens KDE's shortcut window for LucidType.
- **A hotkey KDE left without a key** is shown as not working in Settings, with the same button to set one.
- **Speech goes to your Whisper server**, as on Windows. There is no built-in speech engine on Linux.
- **Terminals aren't supported.** Konsole and other terminals paste with Ctrl+Shift+V, not Ctrl+V, and LucidType can't tell a terminal from any other app. Use it in editors, browsers, mail and chat.
- **Notices close by themselves:** after 8 seconds, or 15 for an error.
- **No terminal steps after install.** LucidType pastes by pressing Ctrl+V on a virtual keyboard. The package sets up access to it for whoever is logged in at the desk; there's no group to join and nothing to edit.

## Changed (Windows, Mac and Linux)

- **A new default Cleanup prompt.** Besides grammar, spelling and filler words, Cleanup now:
  - writes numbers, dates, times, money, percentages and phone numbers the way people type them (3:30 PM, $1,250.50, 25%);
  - turns spoken punctuation ("comma", "question mark", "open quote") into the symbols;
  - turns spoken emoji requests ("thumbs up emoji") into the emoji;
  - honours "new line" and "new paragraph";
  - treats what you said as text to clean up, never as a question to answer.

  If you never edited the Cleanup prompt, you get the new one automatically. If you wrote your own, it is left alone. You can see and edit the prompt in Settings.

Nothing else changes for Windows and Mac in this release.

## Download

- **Linux (Kubuntu, 64-bit):** `lucidtype_0.4.0_amd64.deb`. Open it with your software installer, then start **LucidType** from the app menu.
- **Windows:** `lucidtype.exe` (signed). Replace your old one and run it.
- **Mac:** `LucidType-0.4.0-macOS.zip` (signed and notarized by Apple). Unzip it and move **LucidType** to Applications, replacing the old one.
