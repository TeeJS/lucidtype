# LucidType v0.4.2

**Linux: dictation now works in terminals, and a button fixes typing access.** Nothing changes for Windows and Mac in this release.

## New on Linux

- **Dictation works in terminals.** Konsole and other terminals paste with their own key (Ctrl+Shift+V), which is why 0.4.0 and 0.4.1 could not type into them. LucidType now asks KDE which window is in front and uses the terminal's key when it is a terminal. Every other app is pasted into exactly as before.
- **Fix typing access.** If Linux hasn't given LucidType the virtual keyboard it pastes with, LucidType now says so, opens **Settings → General**, and shows a **Fix typing access** button under **Typing into other apps**. Press it, enter your password in Linux's own dialog, and typing works again. The first-run setup shows the same button, but only when it is needed.
- Cleanup and Rewrite no longer press Ctrl+C in a terminal (there it stops the running command).

## Good to know

- **In a terminal, Cleanup and Rewrite put the new text at the cursor.** A terminal can't replace highlighted text, so use them in editors, browsers, mail and chat.
- **A terminal inside another app** (the built-in terminal of VS Code, for example) looks like that app to KDE, so it is still pasted into with Ctrl+V and still doesn't work.
- **Terminals are recognised on KDE (Kubuntu).** On another desktop LucidType behaves as in 0.4.1.
- If LucidType types `^V` into a terminal it doesn't know yet, [open an issue](https://github.com/TeeJS/lucidtype/issues) and name the terminal: adding it is a one-line change. LucidType's log has a line starting `paste: front window` that shows the name KDE gives it.

## Download

- **Linux (Kubuntu, 64-bit):** `lucidtype_0.4.2_amd64.deb`. Open it with your software installer.
- **Windows, installer:** `lucidtype-setup.exe` (signed).
- **Windows, portable:** `lucidtype.exe` (signed). Replace your old one and run it.
- **Mac:** `LucidType-0.4.2-macOS.zip` (signed and notarized by Apple). Unzip it and move **LucidType** to Applications, replacing the old one.
