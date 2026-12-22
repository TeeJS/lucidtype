; lucidtype.nsi: the Windows installer for LucidType (NSIS 3).
;
; Don't run makensis on this file by hand: packaging\windows\build-installer.ps1
; compiles it TWICE (see "Two passes" below) and signs in between.
;
; What the installer does, and why:
;   - Copies lucidtype.exe to Program Files\LucidType. That needs an
;     administrator once, and it keeps the program out of AppData, where
;     endpoint security often blocks executables.
;   - Drops installed.marker next to the exe. LucidType sees it and keeps
;     config.json in %APPDATA%\LucidType instead of next to the exe, because
;     Program Files is read-only for ordinary users (paths_installed.go).
;   - Copies the speech engine (sherpa-onnx-c-api.dll, onnxruntime.dll) next
;     to it. LucidType loads them only when "Speech to text: On this PC" is
;     on (speech_local_windows.go); otherwise they just sit on disk.
;   - Adds a Start menu shortcut, an optional "start with Windows" shortcut,
;     and an entry in Windows' Apps list to uninstall it.
;   - Does NOT touch the user's settings: uninstalling leaves
;     %APPDATA%\LucidType alone, so a reinstall picks them up again.
;
; The portable version (a zip of lucidtype.exe and the two DLLs) is on every
; release too.
;
; Two passes (why the build script compiles this file twice):
;   NSIS normally creates the uninstaller on the user's PC at install time,
;   so there is never a moment to code-sign it, and an unsigned uninstaller
;   in Program Files is the kind of file endpoint security flags.
;   Pass 1 (/DINNER) builds a tiny throwaway "stub" whose only job is to
;   write the uninstaller into the build folder and quit. The build script
;   runs the stub, signs the uninstaller, then
;   pass 2 builds the real setup, which simply carries that signed file.
;
; Defines the build script passes:
;   /DVERSION=x.y.z       the release version
;   /DROOT=<path>         the repo root
;   /DBUILD_DIR=<path>    where output goes (the repo's build folder)
;   /DSOURCE_EXE=<path>   the (signed) lucidtype.exe to pack   [pass 2 only]
;   /DENGINE_DIR=<path>   the folder holding the two (signed) speech engine DLLs   [pass 2 only]
;   /DINNER               pass 1

Unicode true

!ifndef VERSION
  !error "Pass /DVERSION=x.y.z (use packaging\windows\build-installer.ps1)"
!endif
!ifndef ROOT
  !error "Pass /DROOT=<repo root> (use packaging\windows\build-installer.ps1)"
!endif
!ifndef BUILD_DIR
  !error "Pass /DBUILD_DIR=<build folder> (use packaging\windows\build-installer.ps1)"
!endif

!define APP        "LucidType"
!define UNINST_EXE "Uninstall LucidType.exe"
; Where Windows' Apps list keeps this program's entry. NEVER rename the last
; part: Windows would list a second LucidType instead of updating the first.
!define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\LucidType"
; LucidType holds this mutex while it runs (runningMutexName in
; instance_windows.go). Keep the two names in step.
!define RUNNING_MUTEX "Local\LucidType-Running"
!define RUNNING_TEXT "LucidType is running.$\r$\n$\r$\nQuit it first: right-click its icon in the system tray (click the ^ arrow at the bottom right of the screen) and choose Quit.$\r$\n$\r$\nThen click Retry."

Name "${APP}"
SetCompressor /SOLID lzma

; Both passes ask for an administrator, because the uninstaller inherits this
; setting from pass 1 and it has to remove files from Program Files. The
; build script runs the pass-1 stub with __COMPAT_LAYER=RunAsInvoker, so the
; build itself never shows a UAC prompt.
RequestExecutionLevel admin

!ifdef INNER
  OutFile "${BUILD_DIR}\lucidtype-uninst-stub.exe"
  SilentInstall silent
!else
  !ifndef SOURCE_EXE
    !error "Pass /DSOURCE_EXE=<lucidtype.exe> (use packaging\windows\build-installer.ps1)"
  !endif
  !ifndef ENGINE_DIR
    !error "Pass /DENGINE_DIR=<folder with the speech engine DLLs> (use packaging\windows\build-installer.ps1)"
  !endif
  OutFile "${BUILD_DIR}\lucidtype-setup.exe"
!endif

; Always the real 64-bit Program Files; there is no "choose a folder" page,
; so an upgrade always lands on top of the earlier install.
InstallDir "$PROGRAMFILES64\${APP}"

VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName"     "LucidType"
VIAddVersionKey "FileDescription" "LucidType Setup"
VIAddVersionKey "CompanyName"     "Thomas Schmitz"
VIAddVersionKey "LegalCopyright"  "(c) 2026 Thomas Schmitz"
VIAddVersionKey "FileVersion"     "${VERSION}"
VIAddVersionKey "ProductVersion"  "${VERSION}"

!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "Sections.nsh"
!include "x64.nsh"
!include "FileFunc.nsh"

!define MUI_ICON   "${ROOT}\icon.ico"
!define MUI_UNICON "${ROOT}\icon.ico"
!define MUI_ABORTWARNING
!define MUI_COMPONENTSPAGE_NODESC

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_INSTFILES
; The "Start LucidType now" box on the last page (StartAsDesktopUser below).
!define MUI_FINISHPAGE_RUN
!define MUI_FINISHPAGE_RUN_TEXT "Start LucidType now"
!define MUI_FINISHPAGE_RUN_FUNCTION StartAsDesktopUser
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"

; ---- is LucidType running? ----
; A running exe can't be replaced or removed, so Setup and the uninstaller
; both wait for the user to quit it. The same function is needed twice
; because NSIS keeps installer and uninstaller code apart ("un." prefix).
!macro DefineCheckRunning UN
Function ${UN}CheckRunning
  again:
    ; OpenMutex only succeeds if the mutex exists, i.e. LucidType is running.
    ; 0x100000 = SYNCHRONIZE, the smallest access right.
    System::Call 'kernel32::OpenMutexW(i 0x100000, i 0, w "${RUNNING_MUTEX}") p .r0'
    ${If} $0 <> 0
      System::Call 'kernel32::CloseHandle(p r0)'
      ; /SD IDCANCEL: a silent (/S) run gives up instead of waiting forever.
      MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "${RUNNING_TEXT}" /SD IDCANCEL IDRETRY again
      Abort
    ${EndIf}
FunctionEnd
!macroend
!insertmacro DefineCheckRunning ""
!insertmacro DefineCheckRunning "un."

; ---- what gets installed ----
!ifdef INNER
  ; Pass 1 installs nothing; NSIS just needs one section to exist.
  Section "stub"
  SectionEnd
!else
  Section "LucidType" SecMain
    SectionIn RO                 ; always installed; the box can't be unticked
    SetShellVarContext all       ; shortcuts for all users (Setup may run as another account)
    SetOutPath "$INSTDIR"
    File "/oname=lucidtype.exe" "${SOURCE_EXE}"
    File "${ENGINE_DIR}\sherpa-onnx-c-api.dll"
    File "${ENGINE_DIR}\onnxruntime.dll"
    File "${ROOT}\packaging\windows\installed.marker"
    ; The uninstaller made (and signed) between the two passes.
    File "/oname=${UNINST_EXE}" "${BUILD_DIR}\${UNINST_EXE}"

    CreateShortcut "$SMPROGRAMS\LucidType.lnk" "$INSTDIR\lucidtype.exe"
    ; Remove an earlier "start with Windows" shortcut. The optional section
    ; below puts it back if its box is ticked, so unticking really turns it off.
    Delete "$SMSTARTUP\LucidType.lnk"

    ; The entry in Windows' Apps list. SetRegView 64: this installer is a
    ; 32-bit program, and without it Windows would file the entry under the
    ; 32-bit branch of the registry.
    SetRegView 64
    WriteRegStr   HKLM "${UNINST_KEY}" "DisplayName"          "LucidType"
    WriteRegStr   HKLM "${UNINST_KEY}" "DisplayVersion"       "${VERSION}"
    WriteRegStr   HKLM "${UNINST_KEY}" "Publisher"            "Thomas Schmitz"
    WriteRegStr   HKLM "${UNINST_KEY}" "DisplayIcon"          "$INSTDIR\lucidtype.exe"
    WriteRegStr   HKLM "${UNINST_KEY}" "InstallLocation"      "$INSTDIR"
    WriteRegStr   HKLM "${UNINST_KEY}" "URLInfoAbout"         "https://github.com/TeeJS/lucidtype"
    WriteRegStr   HKLM "${UNINST_KEY}" "UninstallString"      '"$INSTDIR\${UNINST_EXE}"'
    WriteRegStr   HKLM "${UNINST_KEY}" "QuietUninstallString" '"$INSTDIR\${UNINST_EXE}" /S'
    WriteRegDWORD HKLM "${UNINST_KEY}" "NoModify" 1
    WriteRegDWORD HKLM "${UNINST_KEY}" "NoRepair" 1
    ; The size Windows shows in the Apps list, in KB.
    ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
    IntFmt $0 "0x%08X" $0
    WriteRegDWORD HKLM "${UNINST_KEY}" "EstimatedSize" "$0"
  SectionEnd

  ; /o = unticked by default (.onInit ticks it again on an upgrade if it was on).
  Section /o "Start LucidType when Windows starts" SecStartup
    ; The all-users Startup folder, not a registry Run key under the current
    ; user: Setup runs as an administrator, who may be a different account
    ; from the person who will use LucidType.
    SetShellVarContext all
    CreateShortcut "$SMSTARTUP\LucidType.lnk" "$INSTDIR\lucidtype.exe"
  SectionEnd
!endif

Function .onInit
!ifdef INNER
  ; Pass 1: write the uninstaller into the build folder and stop.
  WriteUninstaller "${BUILD_DIR}\${UNINST_EXE}"
  Quit
!else
  ${IfNot} ${RunningX64}
    MessageBox MB_OK|MB_ICONSTOP "LucidType needs 64-bit Windows." /SD IDOK
    Abort
  ${EndIf}
  Call CheckRunning
  ; Upgrading over an install that starts with Windows: keep that choice.
  SetShellVarContext all
  ${If} ${FileExists} "$SMSTARTUP\LucidType.lnk"
    !insertmacro SelectSection ${SecStartup}
  ${EndIf}
!endif
FunctionEnd

; StartAsDesktopUser starts LucidType from the last page's tick box.
; (Defined in both passes: the last page refers to it by name.)
; Setup is running as an administrator. Started directly, LucidType would be
; elevated too, and its hotkeys and pasting would then not reach ordinary
; apps the usual way. Handing the exe to explorer.exe makes the desktop start
; it, without elevation.
; Limit: if Setup was approved with a DIFFERENT administrator account,
; LucidType may start under that account; quit it and start it from the
; Start menu instead.
Function StartAsDesktopUser
  Exec '"$WINDIR\explorer.exe" "$INSTDIR\lucidtype.exe"'
FunctionEnd

; ---- uninstall ----
Function un.onInit
  Call un.CheckRunning
FunctionEnd

Section "Uninstall"
  SetShellVarContext all
  Delete "$SMPROGRAMS\LucidType.lnk"
  Delete "$SMSTARTUP\LucidType.lnk"
  ; Only the files Setup put there, one by one, then the folder if it is
  ; empty. Never a recursive delete of a folder in Program Files.
  Delete "$INSTDIR\lucidtype.exe"
  Delete "$INSTDIR\sherpa-onnx-c-api.dll"
  Delete "$INSTDIR\onnxruntime.dll"
  Delete "$INSTDIR\installed.marker"
  Delete "$INSTDIR\${UNINST_EXE}"
  RMDir "$INSTDIR"
  SetRegView 64
  DeleteRegKey HKLM "${UNINST_KEY}"
  ; %APPDATA%\LucidType (the user's settings) is left alone on purpose.
SectionEnd
