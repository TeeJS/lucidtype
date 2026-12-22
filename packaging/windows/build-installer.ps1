# build-installer.ps1: builds build\lucidtype-setup.exe from an already-built
# (and, for a release, already-signed) lucidtype.exe. Run it from the repo root
# on the build PC, not on a managed work PC.
#
#   Unsigned test build:
#     packaging\windows\build-installer.ps1 -Version 0.4.1
#
#   Release build (signs the uninstaller and the setup):
#     packaging\windows\build-installer.ps1 -Version 0.4.1 -Sign { param($file) <your signing command> $file }
#
# -Version    the release version, without the "v".
# -SourceExe  the lucidtype.exe to pack. Default: lucidtype.exe in the repo root.
#             Sign it BEFORE running this script; it is packed as it is.
# -EngineDir  the folder holding the speech engine DLLs (sherpa-onnx-c-api.dll,
#             onnxruntime.dll; see fetch-speech-engine.ps1). Default: the
#             folder of -SourceExe. Sign them before running this script too.
# -Sign       a script block that signs ONE file and throws (or leaves a
#             non-zero $LASTEXITCODE) if it fails. It is called twice: for
#             the uninstaller, then for lucidtype-setup.exe. Leave it out for
#             an unsigned test build.
# -MakeNsis   path to makensis.exe, if it isn't on PATH or in NSIS's usual folder.
#
# Needs NSIS 3 (https://nsis.sourceforge.io).
#
# Why three steps: NSIS normally creates the uninstaller on the user's PC, so
# it can never be signed. Instead (see the top of lucidtype.nsi):
#   1. compile a throwaway "stub" whose only job is to write the uninstaller,
#   2. run the stub here, then sign the uninstaller it wrote,
#   3. compile the real setup, which carries that signed uninstaller, and sign it.

param(
    [Parameter(Mandatory = $true)][string]$Version,
    [string]$SourceExe = '',
    [string]$EngineDir = '',
    [scriptblock]$Sign = $null,
    [string]$MakeNsis = ''
)

$ErrorActionPreference = 'Stop'

if ($Version -notmatch '^\d+\.\d+\.\d+$') { throw "Version must look like 0.4.1 (got '$Version')." }

$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$root = (Resolve-Path (Join-Path $here '..\..')).Path
$buildDir = Join-Path $root 'build'
$script = Join-Path $here 'lucidtype.nsi'

if ($SourceExe -eq '') { $SourceExe = Join-Path $root 'lucidtype.exe' }
if (-not (Test-Path $SourceExe)) { throw "lucidtype.exe not found at $SourceExe. Build it first." }
$SourceExe = (Resolve-Path $SourceExe).Path
if ($EngineDir -eq '') { $EngineDir = Split-Path -Parent $SourceExe }
foreach ($dll in 'sherpa-onnx-c-api.dll', 'onnxruntime.dll') {
    if (-not (Test-Path (Join-Path $EngineDir $dll))) { throw "$dll not found in $EngineDir. Run packaging\windows\fetch-speech-engine.ps1 first." }
}
$EngineDir = (Resolve-Path $EngineDir).Path

# Find the NSIS compiler.
if ($MakeNsis -eq '') {
    $cmd = Get-Command makensis.exe -ErrorAction SilentlyContinue
    if ($cmd) { $MakeNsis = $cmd.Source }
}
if ($MakeNsis -eq '') {
    foreach ($p in @("${env:ProgramFiles(x86)}\NSIS\makensis.exe", "$env:ProgramFiles\NSIS\makensis.exe")) {
        if (Test-Path $p) { $MakeNsis = $p; break }
    }
}
if ($MakeNsis -eq '' -or -not (Test-Path $MakeNsis)) { throw 'NSIS (makensis.exe) was not found. Pass -MakeNsis <path>.' }

New-Item -ItemType Directory -Force $buildDir | Out-Null
$stub = Join-Path $buildDir 'lucidtype-uninst-stub.exe'
$uninstaller = Join-Path $buildDir 'Uninstall LucidType.exe'
$setup = Join-Path $buildDir 'lucidtype-setup.exe'
# Start clean, so a file left by an earlier run can never be packed by mistake.
foreach ($f in @($stub, $uninstaller, $setup)) {
    if (Test-Path $f) { Remove-Item -Force $f }
}

# Runs makensis with the defines both passes share, plus any extra ones.
function Invoke-MakeNsis([string[]]$Extra) {
    $nsisArgs = @('/V2', "/DVERSION=$Version", "/DROOT=$root", "/DBUILD_DIR=$buildDir") + $Extra + @($script)
    & $MakeNsis @nsisArgs
    if ($LASTEXITCODE -ne 0) { throw "makensis failed with exit code $LASTEXITCODE" }
}

# Signs one file with the caller's script block, then checks Windows agrees.
function Invoke-Sign([string]$File) {
    if (-not $Sign) { return }
    Write-Host "Signing $File"
    $global:LASTEXITCODE = 0
    & $Sign $File
    if ($LASTEXITCODE -ne 0) { throw "Signing failed for $File (exit code $LASTEXITCODE)." }
    $sig = Get-AuthenticodeSignature -FilePath $File
    if ($sig.Status -ne 'Valid') { throw "After signing, $File has signature status '$($sig.Status)'." }
}

# 1. The stub.
Invoke-MakeNsis @('/DINNER')
if (-not (Test-Path $stub)) { throw "makensis reported success but $stub is missing." }

# 2. Run the stub: it writes the uninstaller into build\ and quits at once
#    (it installs nothing). The stub asks for an administrator like the real
#    setup does; RunAsInvoker tells Windows to run it as we are, with no UAC
#    prompt. Its exit code isn't meaningful (it "cancels" itself), so the
#    check is whether the uninstaller appeared.
$oldLayer = $env:__COMPAT_LAYER
$env:__COMPAT_LAYER = 'RunAsInvoker'
try {
    $p = Start-Process -FilePath $stub -Wait -PassThru
} finally {
    $env:__COMPAT_LAYER = $oldLayer
}
if (-not (Test-Path $uninstaller)) { throw "The stub ran (exit code $($p.ExitCode)) but did not write $uninstaller." }
Remove-Item -Force $stub
Invoke-Sign $uninstaller

# 3. The real setup.
Invoke-MakeNsis @("/DSOURCE_EXE=$SourceExe", "/DENGINE_DIR=$EngineDir")
if (-not (Test-Path $setup)) { throw "makensis reported success but $setup is missing." }
Invoke-Sign $setup
# The uninstaller is inside the setup now; the loose copy isn't a release file.
Remove-Item -Force $uninstaller

Write-Host "Built $setup"
if ($Sign) {
    Write-Host 'Signed: the setup and the uninstaller inside it.'
} else {
    Write-Host 'UNSIGNED test build: do not release it.'
}
$inner = Get-AuthenticodeSignature -FilePath $SourceExe
if ($inner.Status -ne 'Valid') { Write-Host "Note: the packed lucidtype.exe is not signed (status '$($inner.Status)')." }
