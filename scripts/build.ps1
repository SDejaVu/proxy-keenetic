# Сборка релиза atsproxy-keenetic под Keenetic / Entware (linux/mipsle, softfloat).
# Запуск из корня репозитория:  powershell -ExecutionPolicy Bypass -File scripts\build.ps1
param(
    [string]$Version = "1.1.1",
    [switch]$SkipIcons
)
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$dist = Join-Path $root "dist"
New-Item -ItemType Directory -Force -Path $dist | Out-Null

if (-not $SkipIcons) {
    python (Join-Path $root "atsproxy\gen_icons.py")
}

$env:CGO_ENABLED = "0"
$env:GOOS = "linux"
$env:GOARCH = "mipsle"
$env:GOMIPS = "softfloat"

Write-Host "==> building atsproxy (mipsle)"
Push-Location (Join-Path $root "atsproxy")
go mod tidy
go build -trimpath -ldflags "-s -w" -o (Join-Path $dist "atsproxy-mipsle") .
Pop-Location

Write-Host "==> building atsredirect (mipsle)"
Push-Location (Join-Path $root "atsredirect")
go mod tidy
go build -trimpath -ldflags "-s -w" -o (Join-Path $dist "atsredirect-mipsle") .
Pop-Location

Write-Host "==> packing release"
python (Join-Path $root "scripts\pack_release.py") $Version

Get-ChildItem $dist | Select-Object Name, Length
