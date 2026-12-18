<#
.SYNOPSIS
Interactive release helper for Orbix Deploy.
Validates SemVer, checks git state, runs local tests/builds, pushes main + annotated tag vX.Y.Z,
and monitors the GitHub Actions Release workflow until completion.

.EXAMPLE
.\scripts\publish-release.ps1

.EXAMPLE
.\scripts\publish-release.ps1 -Version 0.2.1

.EXAMPLE
.\scripts\publish-release.ps1 -Version 0.2.1 -DryRun
#>
[CmdletBinding()]
param(
    [string]$Version = "",
    [switch]$SkipTests,
    [switch]$SkipWait,
    [switch]$AllowDirty,
    [switch]$DryRun
)

$ErrorActionPreference = "Stop"

function Invoke-Step {
    param(
        [string]$Title,
        [scriptblock]$Action
    )
    Write-Host "`n==> $Title" -ForegroundColor Cyan
    & $Action
    if ($LASTEXITCODE -and $LASTEXITCODE -ne 0) {
        throw "Step failed ($Title) with exit code $LASTEXITCODE"
    }
}

function Resolve-GitHubRepo {
    $remote = (git remote get-url origin 2>$null)
    if ($remote -and $remote -match 'github\.com[:/](?<repo>[^/]+/[^/.]+?)(?:\.git)?$') {
        return $Matches['repo']
    }
    return "Orbix-MX/Orbix-Ops"
}

function Get-ChangelogSection {
    param(
        [string]$Path,
        [string]$Tag,
        [string]$CleanVersion
    )
    if (-not (Test-Path $Path)) {
        return ""
    }
    $lines = Get-Content -Path $Path -Encoding UTF8
    $inSection = $false
    $buf = New-Object System.Collections.Generic.List[string]
    foreach ($line in $lines) {
        if ($line -match '^## \[') {
            if ($inSection) { break }
            if ($line.StartsWith("## [$Tag]") -or $line.StartsWith("## [$CleanVersion]")) {
                $inSection = $true
                continue
            }
        } elseif ($inSection) {
            if ($line.Trim() -eq "---") { continue }
            $buf.Add($line)
        }
    }
    return ($buf -join "`n").Trim()
}

$RepoRoot = Resolve-Path (Join-Path $PSScriptRoot "..")
Push-Location $RepoRoot

try {
    $latestTag = (git tag --sort=-v:refname 2>$null | Select-Object -First 1)
    if (-not $latestTag) { $latestTag = "(none)" }
    $currentBranch = (git rev-parse --abbrev-ref HEAD).Trim()
    $headShort = (git rev-parse --short HEAD).Trim()
    $headSubject = (git log -1 --pretty=%s).Trim()
    $ghRepo = Resolve-GitHubRepo

    Write-Host "==========================================" -ForegroundColor DarkCyan
    Write-Host "  Orbix Deploy — Publish New Release" -ForegroundColor White
    Write-Host "==========================================" -ForegroundColor DarkCyan
    Write-Host "  Repository:    $ghRepo"
    Write-Host "  Branch / HEAD: $currentBranch ($headShort - $headSubject)"
    Write-Host "  Latest tag:    $latestTag"
    if ($DryRun) {
        Write-Host "  Mode:          DRY RUN (no git push or tag creation)" -ForegroundColor Yellow
    }

    if ([string]::IsNullOrWhiteSpace($Version)) {
        $Version = Read-Host "`nEnter new SemVer version (e.g. 0.2.1 or v0.2.1)"
    }
    $cleanVer = $Version.Trim().TrimStart('v', 'V')
    if ($cleanVer -notmatch '^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$') {
        throw "Invalid SemVer '$Version'. Expected MAJOR.MINOR.PATCH (e.g. 0.2.1 or 0.3.0-rc.1)."
    }
    $Tag = "v$cleanVer"

    if ($currentBranch -ne "main") {
        $ansBranch = Read-Host "WARNING: You are on branch '$currentBranch' instead of 'main'. Continue anyway? [y/N]"
        if ($ansBranch.Trim().ToLower() -ne "y") {
            throw "Aborted: switch to 'main' before releasing."
        }
    }

    # Check uncommitted changes
    $dirty = git status --porcelain
    if ($dirty -and -not $AllowDirty) {
        Write-Host "`nWARNING: Uncommitted changes detected in your working tree:" -ForegroundColor Yellow
        $dirty | ForEach-Object { Write-Host "  $_" -ForegroundColor Yellow }
        Write-Host "Uncommitted files will NOT be included in tag $Tag." -ForegroundColor Yellow
        $ansDirty = Read-Host "Commit them first (recommended). Abort now? [Y/n]"
        if ($ansDirty.Trim().ToLower() -ne "n") {
            throw "Aborted so you can commit your changes before creating tag $Tag."
        }
    }

    # Verify tag does not already exist locally or on origin
    $localTag = git tag -l $Tag
    if ($localTag) {
        throw "Tag '$Tag' already exists locally. Pick a higher version (never reuse published tags)."
    }
    $remoteTag = git ls-remote --tags origin "refs/tags/$Tag" 2>$null
    if ($remoteTag) {
        throw "Tag '$Tag' already exists on origin. Pick a higher version (never reuse published tags)."
    }

    # Verify CHANGELOG.md contains detailed notes for this version
    $changelogPath = Join-Path $RepoRoot "CHANGELOG.md"
    $changelogNotes = Get-ChangelogSection -Path $changelogPath -Tag $Tag -CleanVersion $cleanVer
    if ([string]::IsNullOrWhiteSpace($changelogNotes)) {
        throw "CHANGELOG.md does not contain a non-empty section '## [$Tag]' (or '## [$cleanVer]'). Document the release changes in CHANGELOG.md and get approval before publishing."
    }

    # Local verification suite
    if (-not $SkipTests) {
        Invoke-Step "Running Go tests (root module)" {
            go test ./...
        }
        Invoke-Step "Running Go tests (cmd/orbix-desktop)" {
            Push-Location "cmd\orbix-desktop"
            try {
                go test ./...
            } finally {
                Pop-Location
            }
        }
        Invoke-Step "Building orbix-desktop frontend (TypeScript + Vite)" {
            Push-Location "cmd\orbix-desktop\frontend"
            try {
                npm run build
            } finally {
                Pop-Location
            }
        }
    } else {
        Write-Host "`n==> Skipping local tests/builds (-SkipTests specified)" -ForegroundColor Yellow
    }

    Write-Host "`nRelease Summary:" -ForegroundColor Green
    Write-Host "  Tag to publish: $Tag"
    Write-Host "  Commit:         $headShort ($headSubject)"
    Write-Host "  Branch push:    origin $currentBranch"
    Write-Host "  Tag push:       origin $Tag"
    Write-Host "  GitHub Repo:    $ghRepo"
    Write-Host "`nChangelog notes (from CHANGELOG.md):" -ForegroundColor Cyan
    Write-Host "------------------------------------------" -ForegroundColor DarkGray
    Write-Host $changelogNotes
    Write-Host "------------------------------------------" -ForegroundColor DarkGray

    if ($DryRun) {
        Write-Host "`n[DRY RUN] Would execute:" -ForegroundColor Yellow
        Write-Host "  git push origin $currentBranch"
        Write-Host "  git tag -a $Tag -m `"Release $Tag`""
        Write-Host "  git push origin $Tag"
        Write-Host "`nDry run completed successfully." -ForegroundColor Green
        return
    }

    $confirm = Read-Host "`nType 'yes' to push $currentBranch and publish tag $Tag"
    if ($confirm.Trim().ToLower() -ne "yes") {
        throw "Release cancelled by user."
    }

    Invoke-Step "Pushing branch '$currentBranch' to origin" {
        git push origin $currentBranch
    }

    Invoke-Step "Creating annotated tag '$Tag'" {
        git tag -a $Tag -m "Release $Tag"
    }

    Invoke-Step "Pushing tag '$Tag' to origin (triggers .github/workflows/release.yml)" {
        git push origin $Tag
    }

    if ($SkipWait) {
        Write-Host "`nTag $Tag pushed. Track progress at: https://github.com/$ghRepo/actions" -ForegroundColor Green
        return
    }

    Write-Host "`n==> Waiting for GitHub Actions Release workflow for $Tag..." -ForegroundColor Cyan
    $headers = @{ "User-Agent" = "orbix-deploy-release-script" }
    $runsUrl = "https://api.github.com/repos/$ghRepo/actions/runs?per_page=10"
    $runId = $null
    $runUrl = "https://github.com/$ghRepo/actions"

    for ($attempt = 1; $attempt -le 12; $attempt++) {
        Start-Sleep -Seconds 5
        try {
            $resp = Invoke-RestMethod -Uri $runsUrl -Headers $headers
            $match = $resp.workflow_runs | Where-Object { $_.name -eq "Release" -and $_.head_branch -eq $Tag } | Select-Object -First 1
            if ($match) {
                $runId = $match.id
                $runUrl = $match.html_url
                break
            }
        } catch {
            # Ignore transient API poll errors
        }
    }

    if (-not $runId) {
        Write-Host "Could not locate the Release run yet (may be private or delayed). Check manually: $runUrl" -ForegroundColor Yellow
        return
    }

    Write-Host "  Workflow URL: $runUrl" -ForegroundColor White
    $singleRunUrl = "https://api.github.com/repos/$ghRepo/actions/runs/$runId"
    $jobsUrl = "https://api.github.com/repos/$ghRepo/actions/runs/$runId/jobs"

    while ($true) {
        try {
            $run = Invoke-RestMethod -Uri $singleRunUrl -Headers $headers
            $jobs = (Invoke-RestMethod -Uri $jobsUrl -Headers $headers).jobs
            $summary = ($jobs | ForEach-Object {
                $st = if ($_.conclusion) { $_.conclusion } else { $_.status }
                "$($_.name)=$st"
            }) -join ", "
            Write-Host ("  [{0}] run={1} ({2})" -f (Get-Date -Format "HH:mm:ss"), $run.status, $summary)

            if ($run.status -eq "completed") {
                if ($run.conclusion -eq "success") {
                    Write-Host "`nRelease $Tag published successfully!" -ForegroundColor Green
                    Write-Host "  GitHub Release: https://github.com/$ghRepo/releases/tag/$Tag"
                    Write-Host "`nVerify with the auto-updater:" -ForegroundColor Cyan
                    Write-Host "  orbix update check"
                    Write-Host "  orbix update apply --stage-only"
                    Write-Host "  orbix update apply --yes"
                    return
                } else {
                    throw "Release workflow finished with conclusion '$($run.conclusion)'. Check logs: $runUrl"
                }
            }
        } catch {
            if ($_.Exception.Message -like "Release workflow finished with conclusion*") {
                throw
            }
            Write-Host "  Warning polling GitHub API: $($_.Exception.Message)" -ForegroundColor Yellow
        }
        Start-Sleep -Seconds 15
    }
} finally {
    Pop-Location
}
