<#
.SYNOPSIS
Orbix Deploy Windows Remote Installer & Updater.

.DESCRIPTION
Downloads the verified Orbix Deploy Windows release from GitHub Releases,
validates its SHA-256 checksum against SHA256SUMS.txt, and installs or upgrades
Orbix Deploy (preserving all data in C:\ProgramData\OrbixDeploy).

.EXAMPLE
irm https://deploy.orbixmx.com/install.ps1 | iex

.EXAMPLE
$env:ORBIX_CHANNEL = "prerelease"; irm https://deploy.orbixmx.com/install.ps1 | iex

.EXAMPLE
& ([scriptblock]::Create((irm https://deploy.orbixmx.com/install.ps1))) -Version v0.4.0-beta.4
#>
[CmdletBinding()]
param(
    [string]$Version = $env:ORBIX_VERSION,
    [ValidateSet("stable", "prerelease")]
    [string]$Channel = $(if ($env:ORBIX_CHANNEL) { $env:ORBIX_CHANNEL } else { "stable" }),
    [switch]$Prerelease,
    [ValidateSet("installer", "portable")]
    [string]$Mode = $(if ($env:ORBIX_MODE) { $env:ORBIX_MODE } else { "installer" }),
    [string]$InstallDir = $(if ($env:ORBIX_INSTALL_DIR) { $env:ORBIX_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "Programs\OrbixDeploy" }),
    [switch]$NoService,
    [switch]$NoDesktopIcon,
    [switch]$Force,
    [switch]$DryRun,
    [string]$Repo = $(if ($env:ORBIX_REPO) { $env:ORBIX_REPO } else { "Orbix-MX/Orbix-Ops" })
)

$ErrorActionPreference = "Stop"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

if ($Prerelease) { $Channel = "prerelease" }
if ($env:ORBIX_FORCE -eq "1" -or $env:ORBIX_FORCE -eq "true") { $Force = $true }

function Write-Step {
    param([string]$Message)
    Write-Host "==> $Message" -ForegroundColor Cyan
}

function Get-InstalledOrbixVersion {
    $uninstallPaths = @(
        "HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\{7E8B4D21-9A14-4F03-B6A2-5D4C1B2A90F1}_is1",
        "HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\{7E8B4D21-9A14-4F03-B6A2-5D4C1B2A90F1}_is1"
    )
    foreach ($regPath in $uninstallPaths) {
        if (Test-Path $regPath) {
            $ver = (Get-ItemProperty -Path $regPath -ErrorAction SilentlyContinue).DisplayVersion
            if ($ver) { return ($ver.Trim().TrimStart('v')) }
        }
    }

    $orbixCmd = Get-Command orbix.exe -ErrorAction SilentlyContinue
    if ($orbixCmd) {
        try {
            $out = & $orbixCmd.Source version 2>$null
            if ($out -match 'orbix\s+v?([^\s]+)') {
                return $Matches[1]
            }
        } catch {
            # Ignore detection errors and continue with install.
        }
    }
    return $null
}

function Resolve-LatestTag {
    param(
        [string]$Repository,
        [string]$ReleaseChannel
    )
    $headers = @{ "User-Agent" = "orbix-deploy-installer" }

    if ($ReleaseChannel -eq "stable") {
        # Resolve GitHub's /releases/latest HTTP redirect first (avoids GitHub API rate limits).
        try {
            $req = [System.Net.HttpWebRequest]::Create("https://github.com/$Repository/releases/latest")
            $req.Method = "HEAD"
            $req.AllowAutoRedirect = $false
            $req.UserAgent = "orbix-deploy-installer"
            $resp = $req.GetResponse()
            try {
                $location = $resp.Headers["Location"]
                if ($location -and $location -match '/releases/tag/([^/?#]+)$') {
                    return $Matches[1]
                }
            } finally {
                $resp.Close()
            }
        } catch [System.Net.WebException] {
            if ($_.Exception.Response) {
                $location = $_.Exception.Response.Headers["Location"]
                $_.Exception.Response.Close()
                if ($location -and $location -match '/releases/tag/([^/?#]+)$') {
                    return $Matches[1]
                }
            }
        }

        $latest = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repository/releases/latest" -Headers $headers
        if ($latest.tag_name) { return [string]$latest.tag_name }
        throw "Could not resolve latest stable release from $Repository. Pass -Version vX.Y.Z or -Prerelease."
    }

    $releases = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repository/releases?per_page=10" -Headers $headers
    $picked = $releases | Where-Object { -not $_.draft } | Select-Object -First 1
    if ($picked -and $picked.tag_name) {
        return [string]$picked.tag_name
    }
    throw "Could not resolve latest prerelease from $Repository. Pass -Version vX.Y.Z explicitly."
}

function Get-ExpectedSha256 {
    param(
        [string]$ChecksumsPath,
        [string]$AssetName
    )
    foreach ($line in (Get-Content -Path $ChecksumsPath)) {
        if ($line -match '^\s*([0-9a-fA-F]{64})\s+\*?(.+?)\s*$') {
            if ($Matches[2] -eq $AssetName) {
                return $Matches[1].ToLowerInvariant()
            }
        }
    }
    return $null
}

function Test-IsAdministrator {
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    $principal = New-Object Security.Principal.WindowsPrincipal($identity)
    return $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

if (-not [Environment]::Is64BitOperatingSystem) {
    throw "Unsupported OS architecture: Orbix Deploy requires 64-bit Windows."
}

if ($Version) {
    $Tag = if ($Version.StartsWith("v")) { $Version.Trim() } else { "v$($Version.Trim())" }
} else {
    Write-Step "Resolving latest $Channel release from $Repo..."
    $Tag = Resolve-LatestTag -Repository $Repo -ReleaseChannel $Channel
}

$Ver = $Tag.TrimStart('v')
if ([string]::IsNullOrWhiteSpace($Ver) -or ($Ver -notmatch '^[0-9A-Za-z._-]+$')) {
    throw "Invalid version string: '$Tag'"
}

$CurrentVer = Get-InstalledOrbixVersion
if ($CurrentVer) {
    if ($CurrentVer -eq $Ver -and -not $Force) {
        Write-Step "Orbix Deploy v$Ver is already installed."
        Write-Host "Pass -Force (or set `$env:ORBIX_FORCE='1') to reinstall."
        return
    }
    $Action = "upgrade ($CurrentVer -> $Ver)"
} else {
    $Action = "install ($Ver)"
}

$Asset = if ($Mode -eq "portable") {
    "orbix-deploy-$Ver-windows-amd64.zip"
} else {
    "OrbixDeploy-Setup-$Ver-windows-amd64.exe"
}

$BaseUrl = "https://github.com/$Repo/releases/download/$Tag"
$AssetUrl = "$BaseUrl/$Asset"
$SumsUrl = "$BaseUrl/SHA256SUMS.txt"

if ($DryRun) {
    Write-Host "Plan:"
    Write-Host "  Action:       $Action"
    Write-Host "  Mode:         $Mode"
    Write-Host "  Release tag:  $Tag"
    Write-Host "  Package URL:  $AssetUrl"
    Write-Host "  Checksums:    $SumsUrl"
    return
}

$TmpDir = Join-Path ([IO.Path]::GetTempPath()) ("orbix-install-" + [Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $TmpDir -Force | Out-Null

try {
    Write-Step "Starting Orbix Deploy $Action ($Mode mode)..."

    $AssetPath = Join-Path $TmpDir $Asset
    $SumsPath = Join-Path $TmpDir "SHA256SUMS.txt"
    $Headers = @{ "User-Agent" = "orbix-deploy-installer" }

    Write-Step "Downloading $Asset..."
    Invoke-WebRequest -Uri $AssetUrl -OutFile $AssetPath -Headers $Headers -UseBasicParsing

    Write-Step "Downloading SHA256SUMS.txt..."
    Invoke-WebRequest -Uri $SumsUrl -OutFile $SumsPath -Headers $Headers -UseBasicParsing

    $ExpectedSha = Get-ExpectedSha256 -ChecksumsPath $SumsPath -AssetName $Asset
    if (-not $ExpectedSha) {
        throw "Checksum for '$Asset' was not found in SHA256SUMS.txt."
    }

    $ActualSha = (Get-FileHash -Path $AssetPath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($ActualSha -ne $ExpectedSha) {
        throw "SHA-256 verification failed for $Asset! Expected $ExpectedSha, got $ActualSha."
    }
    Write-Step "SHA-256 verified ($ActualSha)."

    if ($Mode -eq "installer") {
        $tasks = New-Object System.Collections.Generic.List[string]
        $tasks.Add("addtopath")
        if (-not $NoService) { $tasks.Add("installservice") }
        if (-not $NoDesktopIcon) { $tasks.Add("desktopicon") }

        $innoArgs = @(
            "/VERYSILENT",
            "/SUPPRESSMSGBOXES",
            "/NORESTART",
            "/SP-",
            "/TASKS=$($tasks -join ',')"
        )

        Write-Step "Running Orbix Deploy installer silently..."
        if (Test-IsAdministrator) {
            $proc = Start-Process -FilePath $AssetPath -ArgumentList $innoArgs -Wait -PassThru
        } else {
            Write-Host "Administrator privileges are required; approving the UAC prompt to continue..." -ForegroundColor Yellow
            $proc = Start-Process -FilePath $AssetPath -ArgumentList $innoArgs -Verb RunAs -Wait -PassThru
        }

        if ($proc.ExitCode -ne 0) {
            throw "Installer exited with code $($proc.ExitCode)."
        }

        Write-Host ""
        Write-Step "Orbix Deploy v$Ver installed successfully!"
        Write-Host "  Data dir: C:\ProgramData\OrbixDeploy (preserved across upgrades)"
        Write-Host "  Verify:   open a new terminal and run 'orbix status'"
        Write-Host "  Update:   re-run 'irm https://deploy.orbixmx.com/install.ps1 | iex' or 'winget upgrade OrbixMX.OrbixDeploy'"
    } else {
        Write-Step "Extracting portable binaries to $InstallDir..."
        New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
        Expand-Archive -Path $AssetPath -DestinationPath $InstallDir -Force

        $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
        $entries = @()
        if ($userPath) { $entries = $userPath -split ';' | Where-Object { $_ } }
        if ($entries -notcontains $InstallDir) {
            $newPath = (($entries + $InstallDir) -join ';')
            [Environment]::SetEnvironmentVariable("Path", $newPath, "User")
            Write-Step "Added '$InstallDir' to User PATH."
        }

        Write-Host ""
        Write-Step "Orbix Deploy v$Ver extracted to $InstallDir."
        Write-Host "  Open a new terminal and run: orbix version"
    }
} finally {
    if (Test-Path $TmpDir) {
        Remove-Item -Path $TmpDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}
