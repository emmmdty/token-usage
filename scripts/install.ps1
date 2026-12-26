# token-usage Windows installer: downloads the latest release binary from
# GitHub Releases, verifies its SHA-256 checksum, installs token-usage.exe +
# a `tu.cmd` shortcut, and adds the install directory to the User PATH.
#
# Usage:
#   irm https://raw.githubusercontent.com/emmmdty/token-usage/main/scripts/install.ps1 | iex
#
# Environment:
#   TOKEN_USAGE_INSTALL_DIR   target directory (default: %LOCALAPPDATA%\Programs\token-usage)
#   TOKEN_USAGE_VERSION       install a specific version, e.g. v0.19.0
#   TOKEN_USAGE_NO_PATH       set to 1 to skip updating the User PATH
$ErrorActionPreference = 'Stop'

$Repo = 'emmmdty/token-usage'
$InstallDir = if ($env:TOKEN_USAGE_INSTALL_DIR) {
    $env:TOKEN_USAGE_INSTALL_DIR
} else {
    Join-Path $env:LOCALAPPDATA 'Programs\token-usage'
}
$Version = if ($env:TOKEN_USAGE_VERSION) { $env:TOKEN_USAGE_VERSION.Trim() } else { '' }

function Resolve-Arch {
    $raw = ''
    try {
        $raw = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
    } catch {
        $raw = $env:PROCESSOR_ARCHITECTURE
    }
    switch -Regex ($raw) {
        '^(AMD64|X64)$' { return 'amd64' }
        '^(ARM64|Arm64)$' { return 'arm64' }
        default { throw "Unsupported Windows architecture: $raw" }
    }
}

function Resolve-LatestVersion {
    param([string]$RepoSlug)
    $latestUrl = "https://github.com/$RepoSlug/releases/latest"
    $req = [System.Net.HttpWebRequest]::Create($latestUrl)
    $req.Method = 'HEAD'
    $req.AllowAutoRedirect = $false
    $req.UserAgent = 'token-usage-installer'
    $resp = $req.GetResponse()
    try {
        $loc = $resp.Headers['Location']
    } finally {
        $resp.Close()
    }
    if (-not $loc -or $loc -notmatch '/tag/([^/\s]+)$') {
        throw "Could not determine the latest release tag from $latestUrl"
    }
    return $Matches[1]
}

[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$Arch = Resolve-Arch
if (-not $Version) {
    $Version = Resolve-LatestVersion -RepoSlug $Repo
}

$Asset = "token-usage_windows_${Arch}.exe"
$BaseUrl = "https://github.com/$Repo/releases/download/$Version"
$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("token-usage-install-" + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $TmpDir -Force | Out-Null

try {
    Write-Host "Installing token-usage $Version (windows/$Arch) -> $InstallDir"
    $BinTmp = Join-Path $TmpDir $Asset
    $SumTmp = Join-Path $TmpDir 'checksums.txt'

    Invoke-WebRequest -UseBasicParsing -Uri "$BaseUrl/$Asset" -OutFile $BinTmp
    Invoke-WebRequest -UseBasicParsing -Uri "$BaseUrl/checksums.txt" -OutFile $SumTmp

    $Want = $null
    foreach ($line in (Get-Content -LiteralPath $SumTmp)) {
        if ($line -match '^\s*([0-9a-fA-F]{64})\s+\*?\.?/?(.+?)\s*$') {
            if ($Matches[2] -eq $Asset) {
                $Want = $Matches[1].ToLowerInvariant()
                break
            }
        }
    }
    if (-not $Want) {
        throw "No SHA-256 checksum entry found for $Asset"
    }
    $Got = (Get-FileHash -LiteralPath $BinTmp -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($Got -ne $Want) {
        throw "Checksum mismatch for $Asset (want $Want, got $Got)"
    }

    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
    $Target = Join-Path $InstallDir 'token-usage.exe'
    $OldTarget = "$Target.old"
    if (Test-Path -LiteralPath $OldTarget) {
        Remove-Item -LiteralPath $OldTarget -Force -ErrorAction SilentlyContinue
    }
    $MovedOld = $false
    if (Test-Path -LiteralPath $Target) {
        try {
            Move-Item -LiteralPath $Target -Destination $OldTarget -Force
            $MovedOld = $true
        } catch {
            throw "Failed to replace existing $Target (close running token-usage processes first): $_"
        }
    }
    try {
        Move-Item -LiteralPath $BinTmp -Destination $Target -Force
    } catch {
        if ($MovedOld -and (Test-Path -LiteralPath $OldTarget)) {
            Move-Item -LiteralPath $OldTarget -Destination $Target -Force -ErrorAction SilentlyContinue
        }
        throw
    }
    Remove-Item -LiteralPath $OldTarget -Force -ErrorAction SilentlyContinue

    # Provide a `tu` shortcut alongside token-usage.exe so Windows users can
    # run `tu` directly in PowerShell and cmd.exe without manual alias setup.
    $ShimPath = Join-Path $InstallDir 'tu.cmd'
    $ShimContent = "@echo off`r`n`"%~dp0token-usage.exe`" %*`r`n"
    [System.IO.File]::WriteAllText($ShimPath, $ShimContent, [System.Text.Encoding]::ASCII)

    if ($env:TOKEN_USAGE_NO_PATH -ne '1') {
        $UserPath = [Environment]::GetEnvironmentVariable('Path', 'User')
        $Entries = @()
        if ($UserPath) {
            $Entries = $UserPath -split ';' | Where-Object { $_ -ne '' }
        }
        $NormalizedTarget = $InstallDir.TrimEnd('\').ToLowerInvariant()
        $Exists = $false
        foreach ($e in $Entries) {
            if ($e.TrimEnd('\').ToLowerInvariant() -eq $NormalizedTarget) {
                $Exists = $true
                break
            }
        }
        if (-not $Exists) {
            $NewPath = if ($UserPath) { "$UserPath;$InstallDir" } else { $InstallDir }
            [Environment]::SetEnvironmentVariable('Path', $NewPath, 'User')
            if (($env:Path -split ';') -notcontains $InstallDir) {
                $env:Path = "$env:Path;$InstallDir"
            }
            Write-Host "Added $InstallDir to User PATH (open a new terminal if commands are not found)."
        }
    }

    Write-Host "Done. Run: token-usage --help (or: tu)"
} finally {
    Remove-Item -LiteralPath $TmpDir -Recurse -Force -ErrorAction SilentlyContinue
}
