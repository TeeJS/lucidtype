# LucidType v0.4.1

**New: a Windows installer.** LucidType for Windows now comes two ways: the installer, or the portable exe you already know.

## New

- **`lucidtype-setup.exe`, a Windows installer.** It:
  - installs LucidType to Program Files (it asks for an administrator once);
  - adds **LucidType** to the Start menu;
  - can start LucidType with Windows: tick **Start LucidType when Windows starts** during setup;
  - shows up in Windows' Apps list, where you can uninstall it.
- **Installed copies keep their settings in your user profile** (`%APPDATA%\LucidType`), because Program Files can't be written to. Uninstalling leaves your settings in place, so a reinstall picks them up.

## Good to know

- **The portable `lucidtype.exe` is unchanged** and still on every release. It keeps its settings next to the exe.
- **Moving from portable to installed:** the installed copy doesn't read the portable copy's settings. It starts with the setup window, like a first run.
- **Updating an installed copy:** quit LucidType from its tray icon and run the newer `lucidtype-setup.exe`. There are no automatic updates.
- Nothing changes for Mac and Linux in this release.

## Download

- **Windows, installer:** `lucidtype-setup.exe` (signed).
- **Windows, portable:** `lucidtype.exe` (signed). Replace your old one and run it.
- **Mac:** `LucidType-0.4.1-macOS.zip` (signed and notarized by Apple). Unzip it and move **LucidType** to Applications, replacing the old one.
- **Linux (Kubuntu, 64-bit):** `lucidtype_0.4.1_amd64.deb`. Open it with your software installer.
