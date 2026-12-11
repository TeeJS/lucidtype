# LucidType v0.3.1

**Hotkeys that tell you when they don't work, and new default hotkeys.**

## Fixed

- **A hotkey that can't be used no longer fails silently.** If Windows or macOS refuses one of your hotkeys (usually because another program already has it), LucidType now says so in a notice, names the hotkey and the reason, and opens Settings on that hotkey so you can pick another. The tray menu also shows a **Fix the … hotkey** line until it's sorted.
- **Settings and the setup check your hotkeys for real.** After **Save**, Settings waits for the answer and tells you if a changed hotkey isn't working, on the right tab. The setup's **Try it** step no longer tells you to press a hotkey that failed; it explains the problem and has a **Change the hotkeys** button.
- **A key combination that never reaches LucidType no longer leaves the Change button waiting forever.** While you press keys it shows what has arrived (for example "Ctrl + Alt + …"). If the last key never comes, because another program took the combination first, it says so.
- **New: Choose….** Next to **Change**, **Choose…** lets you pick the modifier keys and the key from a list instead of pressing them. Use it for a combination your keyboard or another program won't let through.

## Changed

- **New default hotkeys for new installs:** Dictate is **Ctrl+Space**, Cleanup is **Ctrl+Shift+Space**, Rewrite is **Alt+Shift+Space** (Mac: Option+Shift+Space). The old ones used the backtick key, which is also the terminal key in Claude and VS Code.
- **If you already use LucidType, your hotkeys stay exactly as they are.** Change them any time in Settings.
- Good to know: while LucidType is running, its hotkeys belong to it. With the new defaults, Ctrl+Space won't select a column in Excel or clear formatting in Word and Outlook, and on a Mac with more than one keyboard language Ctrl+Space is Apple's language switch. If you rely on any of those, pick a different hotkey in Settings.

## Download

- **Windows:** `lucidtype.exe` (signed). Replace your old one and run it.
- **Mac:** `LucidType-0.3.1-macOS.zip` (signed and notarized by Apple). Unzip it and move **LucidType** to Applications, replacing the old one.
