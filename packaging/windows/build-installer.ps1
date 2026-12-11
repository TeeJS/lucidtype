# build-installer.ps1: builds build\lucidtype-setup.exe from an already-built
# (and, for a release, already-signed) lucidtype.exe.
#
#   packaging\windows\build-installer.ps1 -Version 0.4.1
#   packaging\windows\build-installer.ps1 -Version 0.4.1 -SignCommand '<your signing command> $f'
#
# -Version      the release version, without the "v".
# -SourceExe    the lucidtype.exe to pack. Default: lucidtype.exe in the repo root.
# -SignCommand  the command that signs ONE file, with $f where the file name
#               goes (use single quotes so PowerShell leaves $f alone). Setup
#               runs it on the uninstaller and on lucidtype-setup.exe itself.
#               Inside it, write $q wherever the command needs a double
#               quote (Inno Setup's rule; real quotes get mangled on the
#               way through PowerShell), e.g. 'signtool sign /f $qC:\my cert.pfx$q $f'.
#               Leave it out for an unsigned test build.
#
# Needs Inno Setup 6 (https://jrsoftware.org/isinfo.php): ISCC.exe on PATH or
# in its default folder. Run this on the build PC, not on a managed work PC.

param(
    [Parameter(Mandatory = $true)][string]$Version,
    [string]$SourceExe = '',
    [string]$SignCommand = ''
)

$ErrorActionPreference = 'Stop'

$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$root = (Resolve-Path (Join-Path $here '..\..')).Path
if ($SourceExe -eq '') { $SourceExe = Join-Path $root 'lucidtype.exe' }
if (-not (Test-Path $SourceExe)) { throw "lucidtype.exe not found at $SourceExe. Build it first." }
$SourceExe = (Resolve-Path $SourceExe).Path

# Find the Inno Setup compiler.
$iscc = $null
$cmd = Get-Command ISCC.exe -ErrorAction SilentlyContinue
if ($cmd) { $iscc = $cmd.Source }
if (-not $iscc) {
    foreach ($p in @("${env:ProgramFiles(x86)}\Inno Setup 6\ISCC.exe", "$env:ProgramFiles\Inno Setup 6\ISCC.exe")) {
        if (Test-Path $p) { $iscc = $p; break }
    }
}
if (-not $iscc) { throw 'Inno Setup 6 (ISCC.exe) was not found. Install it from https://jrsoftware.org/isinfo.php' }

$isccArgs = @("/DAppVersion=$Version", "/DSourceExe=$SourceExe")
if ($SignCommand -ne '') {
    # /S names a sign tool for the script's SignTool= line; /DSIGN switches that line on.
    $isccArgs += '/DSIGN'
    $isccArgs += "/Slucidsign=$SignCommand"
}
$isccArgs += (Join-Path $here 'lucidtype.iss')

& $iscc @isccArgs
if ($LASTEXITCODE -ne 0) { throw "ISCC failed with exit code $LASTEXITCODE" }

$out = Join-Path $root 'build\lucidtype-setup.exe'
if (-not (Test-Path $out)) { throw "ISCC reported success but $out is missing." }
Write-Host "Built $out"
if ($SignCommand -eq '') { Write-Host 'UNSIGNED test build: do not release it.' }
