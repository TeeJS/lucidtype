# fetch-speech-engine.ps1: puts the speech engine DLLs (sherpa-onnx-c-api.dll
# and onnxruntime.dll) into a folder, ready to ship next to lucidtype.exe.
#
#   packaging\windows\fetch-speech-engine.ps1 -OutDir build\release
#   packaging\windows\fetch-speech-engine.ps1            # next to lucidtype.exe in the repo root (dev builds)
#
# Where they come from: the k2-fsa project's Go module for Windows, at a fixed
# version. Go downloads it through its module proxy and checks it against the
# public checksum database (sum.golang.org), so a changed file is refused.
#
# The version must match third_party\sherpa-onnx\c-api.h: LucidType reads the
# DLLs' structs through that header. Change both together.
#
# The release workflow signs the DLLs after this, then builds lucidtype.exe
# with their SHA-256 baked in (speech_local_windows.go checks them before
# loading). Dev builds skip that check.

param(
    [string]$OutDir = ''
)
$ErrorActionPreference = 'Stop'

$SHERPA_VERSION = 'v1.13.8'
$module = "github.com/k2-fsa/sherpa-onnx-go-windows@$SHERPA_VERSION"

$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$root = (Resolve-Path (Join-Path $here '..\..')).Path
if ($OutDir -eq '') { $OutDir = $root }
New-Item -ItemType Directory -Force $OutDir | Out-Null

$info = go mod download -json $module | ConvertFrom-Json
if ($LASTEXITCODE -ne 0 -or -not $info.Dir) { throw "go mod download $module failed" }
$lib = Join-Path $info.Dir 'lib\x86_64-pc-windows-gnu'
foreach ($dll in 'sherpa-onnx-c-api.dll', 'onnxruntime.dll') {
    $src = Join-Path $lib $dll
    if (-not (Test-Path $src)) { throw "$dll is missing from $lib" }
    Copy-Item $src $OutDir -Force
    # The module cache is read-only; the copy must be writable so it can be signed.
    Set-ItemProperty (Join-Path $OutDir $dll) -Name IsReadOnly -Value $false
    $h = (Get-FileHash (Join-Path $OutDir $dll) -Algorithm SHA256).Hash.ToLower()
    "$dll  $h"
}
