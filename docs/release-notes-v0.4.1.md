# LucidType v0.4.1

**New: a Windows installer.** LucidType for Windows now comes two ways: the installer, or the portable exe you already know.

## New

- **`lucidtype-setup.exe`, a Windows installer.** It:
  - installs LucidType to Program Files (it asks for an administrator once);
  - adds **LucidType** to the Start menu;
  - can start LucidType with Windows: tick **Start LucidType when Windows starts** during setup;
  - shows up in Windows' Apps list, where you can uninstall it.
- **Installed copies keep their settings in your user profile** (`%APPDATA%\LucidType`), because Program Files can't be written to. Uninstalling leaves your settings in place, so a reinstall picks them up.
- **The portable exe lets you choose where settings are kept:** in your user profile (recommended: shared with an installed copy, and they stay when you replace the exe), or in LucidType's own folder (truly portable, as before). The first-run setup asks, and you can change it later in **Settings → General → Keep settings**.

## Good to know

- **The portable `lucidtype.exe` is still on every release.** If you already use it, 0.4.1 asks once where to keep your settings. Your current settings are kept either way.
- **Moving from portable to installed:** run the portable 0.4.1 once and choose **In my user profile**; the installed copy then uses the same settings. Otherwise the installed copy starts with the setup window, like a first run.
- **Updating an installed copy:** quit LucidType from its tray icon and run the newer `lucidtype-setup.exe`. There are no automatic updates.
- Nothing changes for Mac and Linux in this release.

## Download

- **Windows, installer:** `lucidtype-setup.exe` (signed).
- **Windows, portable:** `lucidtype.exe` (signed). Replace your old one and run it.
- **Mac:** `LucidType-0.4.1-macOS.zip` (signed and notarized by Apple). Unzip it and move **LucidType** to Applications, replacing the old one.
- **Linux (Kubuntu, 64-bit):** `lucidtype_0.4.1_amd64.deb`. Open it with your software installer.
