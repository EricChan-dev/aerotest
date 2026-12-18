# AeroTest Universal Binary Installer for Windows PowerShell (amd64 / arm64)
# Supports Global GitHub Releases + China Mirror Speed-Probe Fallback + Strict SHA256 Supply-Chain Verification
#
# Supply-Chain Trust Boundary:
#   - Binary archives (.zip) may fall back to an accelerated mirror when direct GitHub is slow/unreachable.
#   - Verification hashes are ALWAYS anchored to `AEROTEST_EXPECTED_SHA256` (if pinned) or fetched directly
#     from official GitHub (`$PrimaryBase`). Mirror fallback for `SHA256SUMS.txt` is blocked unless the user
#     explicitly opts in via `AEROTEST_ALLOW_MIRROR_CHECKSUM=1`.
# License: MIT

[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$ErrorActionPreference = "Stop"

$Repo = if ($env:AEROTEST_REPO) { $env:AEROTEST_REPO } else { "yingshuaichen/aerotest" }
$Version = if ($env:AEROTEST_VERSION) { $env:AEROTEST_VERSION } else { "latest" }
$InstallDir = if ($env:AEROTEST_INSTALL_DIR) { $env:AEROTEST_INSTALL_DIR } else { Join-Path $HOME ".aerotest\bin" }
$PrimaryBase = if ($env:AEROTEST_GITHUB_BASE) { $env:AEROTEST_GITHUB_BASE.TrimEnd("/") } else { "https://github.com" }
$CnMirrorBase = if ($env:AEROTEST_CN_MIRROR) { $env:AEROTEST_CN_MIRROR.TrimEnd("/") } else { "https://gh-proxy.com/https://github.com" }
$FallbackVersion = "v1.2.1"
$AllowMirrorChecksum = ($env:AEROTEST_ALLOW_MIRROR_CHECKSUM -eq "1")
$PinnedSha256 = if ($env:AEROTEST_EXPECTED_SHA256) { $env:AEROTEST_EXPECTED_SHA256.Trim().ToLowerInvariant() } else { "" }

function Write-AeroInfo([string]$Message) {
  Write-Host "[AeroTest] $Message"
}

function Test-ValidSha256([string]$Candidate) {
  return [bool]($Candidate -and ($Candidate -match "^[0-9a-f]{64}$"))
}

function Get-TargetArch {
  $rawArch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString().ToLowerInvariant()
  switch ($rawArch) {
    "x64"   { return "amd64" }
    "arm64" { return "arm64" }
    default { throw "Unsupported Windows CPU architecture: $rawArch (expected amd64 or arm64)." }
  }
}

function Select-DownloadBase {
  if ($env:AEROTEST_MIRROR) {
    return $env:AEROTEST_MIRROR.TrimEnd("/")
  }
  try {
    $null = Invoke-WebRequest -Uri "$PrimaryBase/$Repo" -Method Head -TimeoutSec 4 -UseBasicParsing
    return $PrimaryBase
  } catch {
    Write-AeroInfo "Direct GitHub probe timed out; using accelerated mirror for binary archive ($CnMirrorBase)."
    return $CnMirrorBase
  }
}

function Invoke-ArchiveDownloadWithFallback([string]$RelPath, [string]$OutFile, [string]$PreferredBase) {
  try {
    Invoke-WebRequest -Uri "$PreferredBase/$RelPath" -OutFile $OutFile -TimeoutSec 120 -UseBasicParsing
    return
  } catch {
    $FallbackBase = if ($PreferredBase -eq $CnMirrorBase) { $PrimaryBase } else { $CnMirrorBase }
    Write-AeroInfo "Primary archive download failed; retrying via fallback endpoint: $FallbackBase/$RelPath"
    Invoke-WebRequest -Uri "$FallbackBase/$RelPath" -OutFile $OutFile -TimeoutSec 120 -UseBasicParsing
  }
}

function Invoke-AuthoritativeChecksumDownload([string]$RelPath, [string]$OutFile) {
  try {
    Invoke-WebRequest -Uri "$PrimaryBase/$RelPath" -OutFile $OutFile -TimeoutSec 30 -UseBasicParsing
    return
  } catch {
    if ($AllowMirrorChecksum) {
      $MirrorBase = if ($env:AEROTEST_MIRROR) { $env:AEROTEST_MIRROR.TrimEnd("/") } else { $CnMirrorBase }
      Write-AeroInfo "WARNING: Official GitHub checksum endpoint unreachable; fetching SHA256SUMS.txt from mirror because AEROTEST_ALLOW_MIRROR_CHECKSUM=1 is set."
      Invoke-WebRequest -Uri "$MirrorBase/$RelPath" -OutFile $OutFile -TimeoutSec 30 -UseBasicParsing
      return
    }
    throw "Failed to fetch authoritative SHA256SUMS.txt from official GitHub ($PrimaryBase). Pin AEROTEST_EXPECTED_SHA256=<64-hex-sha256> or explicitly opt in via AEROTEST_ALLOW_MIRROR_CHECKSUM=1."
  }
}

if ($PinnedSha256 -and -not (Test-ValidSha256 $PinnedSha256)) {
  throw "Invalid AEROTEST_EXPECTED_SHA256 format (expected 64 hex characters)."
}

$Arch = Get-TargetArch
$ChecksumsName = "SHA256SUMS.txt"

if ($Version -eq "latest") {
  $ResolvedTag = ""
  try {
    $Resp = Invoke-WebRequest -Uri "$PrimaryBase/$Repo/releases/latest" -MaximumRedirection 5 -TimeoutSec 8 -UseBasicParsing
    $FinalUri = ""
    if ($Resp.BaseResponse -and $Resp.BaseResponse.ResponseUri) {
      $FinalUri = [string]$Resp.BaseResponse.ResponseUri.AbsoluteUri
    } elseif ($Resp.BaseResponse -and $Resp.BaseResponse.RequestMessage -and $Resp.BaseResponse.RequestMessage.RequestUri) {
      $FinalUri = [string]$Resp.BaseResponse.RequestMessage.RequestUri.AbsoluteUri
    }
    if ($FinalUri -match "/releases/tag/([^/?#]+)") {
      $ResolvedTag = $Matches[1]
    }
  } catch {
    $ResolvedTag = ""
  }

  if (-not $ResolvedTag) {
    try {
      $ReleaseMeta = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -Headers @{ "User-Agent" = "AeroTest-Installer" } -TimeoutSec 10
      if ($ReleaseMeta -and $ReleaseMeta.tag_name) {
        $ResolvedTag = [string]$ReleaseMeta.tag_name
      }
    } catch {
      $ResolvedTag = ""
    }
  }

  if (-not $ResolvedTag) {
    $ResolvedTag = $FallbackVersion
  }

  $CleanVer = $ResolvedTag.TrimStart("v")
  $Version = "v$CleanVer"
  $ReleasePrefix = "$Repo/releases/download/v$CleanVer"
  $ArchiveName = "aerotest-v$CleanVer-windows-$Arch.zip"
} else {
  $CleanVer = $Version.TrimStart("v")
  $ReleasePrefix = "$Repo/releases/download/v$CleanVer"
  $ArchiveName = "aerotest-v$CleanVer-windows-$Arch.zip"
}

$BaseUrl = Select-DownloadBase
$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("aerotest_install_" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $TmpDir -Force | Out-Null

try {
  $ArchivePath = Join-Path $TmpDir $ArchiveName
  $ChecksumsPath = Join-Path $TmpDir $ChecksumsName

  Write-AeroInfo "Detected platform: windows/$Arch (version: $Version)"
  Write-AeroInfo "Downloading $ArchiveName..."
  Invoke-ArchiveDownloadWithFallback -RelPath "$ReleasePrefix/$ArchiveName" -OutFile $ArchivePath -PreferredBase $BaseUrl

  $ExpectedHash = $PinnedSha256
  if (-not $ExpectedHash) {
    Write-AeroInfo "Fetching authoritative $ChecksumsName..."
    Invoke-AuthoritativeChecksumDownload -RelPath "$ReleasePrefix/$ChecksumsName" -OutFile $ChecksumsPath

    foreach ($Line in Get-Content -Path $ChecksumsPath) {
      $Parts = $Line.Trim() -split "\s+"
      if ($Parts.Count -ge 2) {
        $FileName = $Parts[1].TrimStart("*")
        if ($FileName -eq $ArchiveName) {
          $ExpectedHash = $Parts[0].ToLowerInvariant()
          break
        }
      }
    }
  }

  if (-not (Test-ValidSha256 $ExpectedHash)) {
    throw "Invalid or missing 64-char hex SHA256 checksum entry for $ArchiveName."
  }

  $ActualHash = (Get-FileHash -Path $ArchivePath -Algorithm SHA256).Hash.ToLowerInvariant()
  if (-not (Test-ValidSha256 $ActualHash)) {
    throw "Failed to compute valid 64-char hex SHA256 digest for $ArchiveName."
  }
  if ($ActualHash -ne $ExpectedHash) {
    throw "SHA256 verification failed for $ArchiveName! Expected: $ExpectedHash, Actual: $ActualHash"
  }
  Write-AeroInfo "SHA256 checksum verified: $ActualHash"

  $ExtractDir = Join-Path $TmpDir "extracted"
  Expand-Archive -Path $ArchivePath -DestinationPath $ExtractDir -Force
  New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null

  $Installed = 0
  foreach ($Bin in @("aerotest.exe", "aerotest-server.exe", "aerotest-agent.exe")) {
    $Candidate = Join-Path $ExtractDir $Bin
    if (Test-Path $Candidate) {
      $StagedBin = Join-Path $InstallDir (".$Bin.tmp.$PID")
      Copy-Item -Path $Candidate -Destination $StagedBin -Force
      Move-Item -Path $StagedBin -Destination (Join-Path $InstallDir $Bin) -Force
      $Installed++
    }
  }

  # Ensure unified 'aerotest.exe' command exists even when archive packages 'aerotest-server.exe'
  $UnifiedBin = Join-Path $InstallDir "aerotest.exe"
  $ServerBin = Join-Path $InstallDir "aerotest-server.exe"
  if ((-not (Test-Path $UnifiedBin)) -and (Test-Path $ServerBin)) {
    $StagedUnified = Join-Path $InstallDir (".aerotest.exe.tmp.$PID")
    Copy-Item -Path $ServerBin -Destination $StagedUnified -Force
    Move-Item -Path $StagedUnified -Destination $UnifiedBin -Force
  }

  if ($Installed -eq 0) {
    throw "Extracted archive did not contain expected AeroTest Windows executable."
  }

  $UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
  if (-not $UserPath) { $UserPath = "" }
  if (($UserPath -split ";") -notcontains $InstallDir) {
    $NewPath = if ($UserPath.Length -gt 0) { "$UserPath;$InstallDir" } else { $InstallDir }
    [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
    $env:Path = "$env:Path;$InstallDir"
    Write-AeroInfo "Added $InstallDir to your User PATH."
  }

  Write-AeroInfo "Installed AeroTest to $InstallDir"
  Write-AeroInfo "Run 'aerotest up' to start AeroTest Studio on http://127.0.0.1:8080"
} finally {
  if (Test-Path $TmpDir) {
    Remove-Item -Path $TmpDir -Recurse -Force -ErrorAction SilentlyContinue
  }
}
