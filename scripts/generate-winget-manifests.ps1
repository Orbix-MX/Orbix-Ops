<#
.SYNOPSIS
Generates winget-pkgs manifests (v1.10.0) for OrbixMX.OrbixDeploy from a published GitHub Release.

.DESCRIPTION
Downloads SHA256SUMS.txt for the given release tag (unless -Sha256 is provided) and writes
the three standard winget manifest files under:
  <OutputDir>\o\OrbixMX\OrbixDeploy\<Version>\

.EXAMPLE
.\scripts\generate-winget-manifests.ps1 -Version 0.3.0
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$Version,
    [string]$OutputDir = "installers\winget\manifests",
    [string]$Repo = "Orbix-MX/Orbix-Ops",
    [string]$Sha256 = "",
    [string]$ReleaseDate = ""
)

$ErrorActionPreference = "Stop"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$Ver = $Version.Trim().TrimStart('v')
if ($Ver -notmatch '^[0-9]+\.[0-9]+\.[0-9]+([.-][0-9A-Za-z.]+)?$') {
    throw "Invalid SemVer version: '$Version'"
}
$Tag = "v$Ver"
$AssetName = "OrbixDeploy-Setup-$Ver-windows-amd64.exe"
$InstallerUrl = "https://github.com/$Repo/releases/download/$Tag/$AssetName"
$SumsUrl = "https://github.com/$Repo/releases/download/$Tag/SHA256SUMS.txt"

if (-not $Sha256) {
    Write-Host "==> Fetching SHA256SUMS.txt for $Tag..."
    $sumsText = Invoke-RestMethod -Uri $SumsUrl -Headers @{ "User-Agent" = "orbix-deploy-winget-gen" }
    foreach ($line in ($sumsText -split "`r?`n")) {
        if ($line -match '^\s*([0-9a-fA-F]{64})\s+\*?(.+?)\s*$') {
            if ($Matches[2] -eq $AssetName) {
                $Sha256 = $Matches[1].ToUpperInvariant()
                break
            }
        }
    }
    if (-not $Sha256) {
        throw "Could not find checksum for '$AssetName' in $SumsUrl"
    }
} else {
    $Sha256 = $Sha256.Trim().ToUpperInvariant()
    if ($Sha256 -notmatch '^[0-9A-F]{64}$') {
        throw "Invalid SHA-256 hash: '$Sha256'"
    }
}

if (-not $ReleaseDate) {
    try {
        $rel = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/tags/$Tag" -Headers @{ "User-Agent" = "orbix-deploy-winget-gen" }
        if ($rel.published_at) {
            $ReleaseDate = ([DateTime]::Parse($rel.published_at)).ToUniversalTime().ToString("yyyy-MM-dd")
        }
    } catch {
        # Optional field; fall back to omitting ReleaseDate if API unavailable.
    }
}

$ManifestDir = Join-Path $OutputDir "o\OrbixMX\OrbixDeploy\$Ver"
New-Item -ItemType Directory -Path $ManifestDir -Force | Out-Null

$VersionManifest = @"
# yaml-language-server: `$schema=https://aka.ms/winget-manifest.version.1.10.0.schema.json

PackageIdentifier: OrbixMX.OrbixDeploy
PackageVersion: $Ver
DefaultLocale: en-US
ManifestType: version
ManifestVersion: 1.10.0
"@

$ReleaseDateLine = if ($ReleaseDate) { "ReleaseDate: $ReleaseDate`n" } else { "" }

$InstallerManifest = @"
# yaml-language-server: `$schema=https://aka.ms/winget-manifest.installer.1.10.0.schema.json

PackageIdentifier: OrbixMX.OrbixDeploy
PackageVersion: $Ver
InstallerLocale: en-US
Platform:
- Windows.Desktop
MinimumOSVersion: 10.0.17763.0
InstallerType: inno
Scope: machine
InstallModes:
- interactive
- silent
- silentWithProgress
UpgradeBehavior: install
Commands:
- orbix
${ReleaseDateLine}AppsAndFeaturesEntries:
- DisplayName: Orbix Deploy
  Publisher: Orbix Deploy
  ProductCode: '{7E8B4D21-9A14-4F03-B6A2-5D4C1B2A90F1}_is1'
Installers:
- Architecture: x64
  InstallerUrl: $InstallerUrl
  InstallerSha256: $Sha256
ManifestType: installer
ManifestVersion: 1.10.0
"@

$LocaleManifest = @"
# yaml-language-server: `$schema=https://aka.ms/winget-manifest.defaultLocale.1.10.0.schema.json

PackageIdentifier: OrbixMX.OrbixDeploy
PackageVersion: $Ver
PackageLocale: en-US
Publisher: Orbix MX
PublisherUrl: https://github.com/Orbix-MX
PublisherSupportUrl: https://github.com/$Repo/issues
PackageName: Orbix Deploy
PackageUrl: https://deploy.orbixmx.com
License: MIT
LicenseUrl: https://github.com/$Repo/blob/main/LICENSE
ShortDescription: Self-hosted native PaaS for Python, Go, Node.js, and AI services without Docker.
Tags:
- paas
- deploy
- devops
- self-hosted
- python
- golang
- nodejs
- ai
ReleaseNotesUrl: https://github.com/$Repo/releases/tag/$Tag
ManifestType: defaultLocale
ManifestVersion: 1.10.0
"@

$utf8NoBom = New-Object System.Text.UTF8Encoding($false)
[IO.File]::WriteAllText((Join-Path $ManifestDir "OrbixMX.OrbixDeploy.yaml"), ($VersionManifest -replace "`r`n", "`n") + "`n", $utf8NoBom)
[IO.File]::WriteAllText((Join-Path $ManifestDir "OrbixMX.OrbixDeploy.installer.yaml"), ($InstallerManifest -replace "`r`n", "`n") + "`n", $utf8NoBom)
[IO.File]::WriteAllText((Join-Path $ManifestDir "OrbixMX.OrbixDeploy.locale.en-US.yaml"), ($LocaleManifest -replace "`r`n", "`n") + "`n", $utf8NoBom)

Write-Host "==> Generated winget manifests in $ManifestDir"
Write-Host "    InstallerUrl:    $InstallerUrl"
Write-Host "    InstallerSha256: $Sha256"
