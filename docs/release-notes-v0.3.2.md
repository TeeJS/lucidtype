# LucidType v0.3.2

**LucidType now tells you when something goes wrong, and takes you to the setting that fixes it.**

## Fixed

Each of these used to fail silently: you talked and nothing happened. Now you get a notice, and Settings opens on the right tab once your recording is finished (never while you are still talking, so it can't take the cursor from the app you're typing in).

- **No speech server set up, or the speech server stops answering.** Settings opens on **Dictation**.
- **The microphone fails, isn't the one you picked, or is too quiet to hear.** Settings opens on **Audio**.
- **A paste fails (Windows).** The notice says whether your text is on the clipboard, so you can press Ctrl+V yourself.
- **The settings file can't be read.** LucidType starts with default settings, says so, and keeps your old file beside it instead of overwriting it.

## Changed

- The last setup step (**Try it**) has an **Open Settings** button, instead of telling you where to find Settings.

## Download

- **Windows:** `lucidtype.exe` (signed). Replace your old one and run it.
- **Mac:** `LucidType-0.3.2-macOS.zip` (signed and notarized by Apple). Unzip it and move **LucidType** to Applications, replacing the old one.
