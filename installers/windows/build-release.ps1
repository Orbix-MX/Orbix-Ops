<#
.SYNOPSIS
Builds all Orbix Deploy Windows release binaries (orbixd, orbix, orbix-desktop)
and optionally compiles the Inno Setup installer if ISCC.exe is installed.
#>
param(
    [string]$Version = "0.1.0",
    [switch]$RequireInstaller
)

$ErrorActionPreference = "Stop"
$RepoRoot = Resolve-Path (Join-Path $PSScriptRoot "..\..")
Push-Location $RepoRoot

try {
    $Commit = (git rev-parse --short HEAD 2>$null)
    if (-not $Commit) { $Commit = "local" }
    $BuildDate = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
    $LDFlags = "-s -w -X github.com/orbix-deploy/orbix-deploy/internal/core.Version=$Version -X github.com/orbix-deploy/orbix-deploy/internal/core.Commit=$Commit -X github.com/orbix-deploy/orbix-deploy/internal/core.BuildDate=$BuildDate"

    New-Item -ItemType Directory -Force -Path "bin", "dist" | Out-Null

    Write-Host "==> Building orbix-desktop / embedded Web UI frontend..."
    Push-Location cmd\orbix-desktop\frontend
    npm ci
    npm run build
    Pop-Location

    Write-Host "==> Building orbixd.exe ($Version)..."
    go build -trimpath -ldflags $LDFlags -o bin\orbixd.exe .\cmd\orbixd

    Write-Host "==> Building orbix.exe ($Version)..."
    go build -trimpath -ldflags $LDFlags -o bin\orbix.exe .\cmd\orbix

    Write-Host "==> Building orbix-desktop.exe via Wails v2..."
    Push-Location cmd\orbix-desktop
    $DesktopLDFlags = "-s -w -X main.Version=$Version -X main.Commit=$Commit -X main.BuildDate=$BuildDate"
    $Wails = Get-Command wails -ErrorAction SilentlyContinue
    if (-not $Wails) { $Wails = Join-Path $env:USERPROFILE "go\bin\wails.exe" }
    & $Wails build -s -trimpath -ldflags $DesktopLDFlags -o orbix-desktop.exe
    Pop-Location
    Copy-Item "cmd\orbix-desktop\build\bin\orbix-desktop.exe" "bin\orbix-desktop.exe" -Force

    $IsccPath = $null
    $IsccCmd = Get-Command ISCC.exe -ErrorAction SilentlyContinue
    if ($IsccCmd) {
        $IsccPath = $IsccCmd.Source
    } else {
        $candidates = @(
            (Join-Path $env:LOCALAPPDATA "Programs\Inno Setup 6\ISCC.exe"),
            "C:\Program Files (x86)\Inno Setup 6\ISCC.exe",
            "C:\Program Files\Inno Setup 6\ISCC.exe"
        )
        $IsccPath = $candidates | Where-Object { Test-Path $_ } | Select-Object -First 1
    }

    if ($IsccPath) {
        Write-Host "==> Compiling Windows Inno Setup Installer via $IsccPath..."
        & $IsccPath "/DMyAppVersion=$Version" "installers\windows\orbix-deploy.iss"
        if ($LASTEXITCODE -ne 0) { throw "ISCC.exe failed with exit code $LASTEXITCODE" }
    } elseif ($RequireInstaller) {
        throw "Inno Setup (ISCC.exe) not found and -RequireInstaller was specified."
    } else {
        Write-Host "==> Inno Setup (ISCC.exe) not found; skipped .exe installer compilation. Binaries ready in bin\"
    }

    Write-Host "==> Build complete:"
    Get-ChildItem bin\*.exe | Format-Table Name, Length, LastWriteTime
} finally {
    Pop-Location
}
