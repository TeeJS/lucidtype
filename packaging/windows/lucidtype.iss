; lucidtype.iss: the Windows installer for LucidType (Inno Setup 6).
;
; Build it with packaging\windows\build-installer.ps1, which passes the
; version and (for a release) the signing command. By hand:
;
;   ISCC.exe /DAppVersion=0.4.1 packaging\windows\lucidtype.iss
;
; Output: build\lucidtype-setup.exe
;
; What the installer does, and why:
;   - Copies lucidtype.exe to Program Files\LucidType. That needs an
;     administrator once, and it keeps the program out of AppData, where
;     endpoint security often blocks executables.
;   - Drops installed.marker next to the exe. LucidType sees it and keeps
;     config.json in %APPDATA%\LucidType instead of next to the exe, because
;     Program Files is read-only for ordinary users (paths_installed.go).
;   - Adds a Start menu shortcut, an optional "start with Windows" shortcut,
;     and an entry in Windows' Apps list to uninstall it.
;   - Does NOT touch the user's settings: uninstalling leaves
;     %APPDATA%\LucidType alone, so a reinstall picks them up again.
;
; The portable lucidtype.exe is unchanged and stays on every release.

#ifndef AppVersion
  #error Pass the version: ISCC /DAppVersion=x.y.z lucidtype.iss
#endif

; The signed lucidtype.exe to pack. Default: the repo root, where
; "go build ... -o lucidtype.exe" puts it.
#ifndef SourceExe
  #define SourceExe "..\..\lucidtype.exe"
#endif

[Setup]
; AppId identifies LucidType to Windows across versions. NEVER change it:
; a new id would install a second copy instead of upgrading the first.
AppId={{8E2B6C1F-5A47-4D0B-9C3E-7F1A2D4B6E90}
AppName=LucidType
AppVersion={#AppVersion}
AppVerName=LucidType {#AppVersion}
AppPublisher=Thomas Schmitz
AppPublisherURL=https://github.com/TeeJS/lucidtype
AppSupportURL=https://github.com/TeeJS/lucidtype/issues
AppUpdatesURL=https://github.com/TeeJS/lucidtype/releases/latest
VersionInfoVersion={#AppVersion}

; {autopf} is Program Files. With PrivilegesRequired=admin it is the real
; one for all users, never a per-user folder under AppData.
DefaultDirName={autopf}\LucidType
PrivilegesRequired=admin
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible

; One Start menu shortcut, no group folder, so there is nothing to ask.
DisableProgramGroupPage=yes
DisableDirPage=auto

OutputDir=..\..\build
OutputBaseFilename=lucidtype-setup
SetupIconFile=..\..\icon.ico
UninstallDisplayIcon={app}\lucidtype.exe
UninstallDisplayName=LucidType
WizardStyle=modern
Compression=lzma2
SolidCompression=yes

; LucidType holds this mutex while it runs (runningMutexName in
; instance_windows.go; "Local\" there is this same per-session namespace).
; Setup and the uninstaller refuse to go on until it is gone, because a
; running exe can't be replaced or removed.
AppMutex=LucidType-Running
; We handle "is it running" ourselves with the mutex above; Windows' Restart
; Manager can't close a tray app cleanly.
CloseApplications=no

; Signing. A release build passes /DSIGN and /Slucidsign="<command> $f" so
; that Setup signs the uninstaller it creates and then itself; an unsigned
; uninstaller is the kind of file endpoint security flags. A test build
; leaves SIGN out and nothing is signed.
#ifdef SIGN
SignTool=lucidsign
SignedUninstaller=yes
#endif

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Messages]
; Shown when the mutex above exists. Says exactly how to quit a tray app.
SetupAppRunningError=LucidType is running.%n%nQuit it first: right-click its icon in the system tray (click the ^ arrow at the bottom right of the screen) and choose Quit. Then click OK to continue, or Cancel to exit.
UninstallAppRunningError=LucidType is running.%n%nQuit it first: right-click its icon in the system tray (click the ^ arrow at the bottom right of the screen) and choose Quit. Then click OK to continue, or Cancel to exit.

[Tasks]
Name: "startup"; Description: "Start LucidType when Windows starts"; Flags: unchecked

[InstallDelete]
; Remove an earlier "start with Windows" shortcut first. [Icons] below puts
; it back only if the box is ticked this time, so unticking it on an upgrade
; really turns it off.
Type: files; Name: "{commonstartup}\LucidType.lnk"

[Files]
Source: "{#SourceExe}"; DestDir: "{app}"; DestName: "lucidtype.exe"; Flags: ignoreversion
Source: "installed.marker"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\LucidType"; Filename: "{app}\lucidtype.exe"
; The all-users Startup folder, not a registry Run key under the current
; user: Setup runs as an administrator, who may be a different account from
; the person who will use LucidType.
Name: "{commonstartup}\LucidType"; Filename: "{app}\lucidtype.exe"; Tasks: startup

[Run]
; runasoriginaluser: start LucidType as the person at the desk, not as the
; administrator Setup runs as. Otherwise its settings would land in the
; administrator's profile and its hotkeys would run elevated.
Filename: "{app}\lucidtype.exe"; Description: "Start LucidType now"; Flags: nowait postinstall skipifsilent runasoriginaluser
