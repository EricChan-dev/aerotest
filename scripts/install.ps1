# AeroTest Universal Binary Installer for Windows PowerShell (amd64 / arm64)
# Supports Global GitHub Releases + China Mirror Speed-Probe Fallback + Mandatory SHA256 Verification
# License: MIT

$ErrorActionPreference = "Stop"

$Repo = if ($env:AEROTEST_REPO) { $env:AEROTEST_REPO } else { "EricChan-dev/aerotest" }
$Version = if ($env:AEROTEST_VERSION) { $env:AEROTEST_VERSION } else { "latest" }
$InstallDir = if ($env:AEROTEST_INSTALL_DIR) { $env:AEROTEST_INSTALL_DIR } else { Join-Path $HOME ".aerotest\bin" }
$PrimaryBase = if ($env:AEROTEST_GITHUB_BASE) { $env:AEROTEST_GITHUB_BASE.TrimEnd("/") } else { "https://github.com" }
$CnMirrorBase = if ($env:AEROTEST_CN_MIRROR) { $env:AEROTEST_CN_MIRROR.TrimEnd("/") } else { "https://mirror.ghproxy.com/https://github.com" }

function Write-AeroInfo([string]$Message) {
  Write-Host "[AeroTest] $Message"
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
    Write-AeroInfo "Direct GitHub probe timed out; falling back to accelerated mirror ($CnMirrorBase)."
    return $CnMirrorBase
  }
}

function Invoke-DownloadWithFallback([string]$RelPath, [string]$OutFile, [string]$PreferredBase) {
  try {
    Invoke-WebRequest -Uri "$PreferredBase/$RelPath" -OutFile $OutFile -TimeoutSec 120 -UseBasicParsing
    return
  } catch {
    $FallbackBase = if ($PreferredBase -eq $CnMirrorBase) { $PrimaryBase } else { $CnMirrorBase }
    Write-AeroInfo "Primary download failed; retrying via fallback endpoint: $FallbackBase/$RelPath"
    Invoke-WebRequest -Uri "$FallbackBase/$RelPath" -OutFile $OutFile -TimeoutSec 120 -UseBasicParsing
  }
}

$Arch = Get-TargetArch
$ArchiveName = "aerotest_windows_$Arch.zip"
$ChecksumsName = "checksums.txt"

if ($Version -eq "latest") {
  $ReleasePrefix = "$Repo/releases/latest/download"
} else {
  $CleanVer = $Version.TrimStart("v")
  $ReleasePrefix = "$Repo/releases/download/v$CleanVer"
}

$BaseUrl = Select-DownloadBase
$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("aerotest_install_" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $TmpDir -Force | Out-Null

try {
  $ArchivePath = Join-Path $TmpDir $ArchiveName
  $ChecksumsPath = Join-Path $TmpDir $ChecksumsName

  Write-AeroInfo "Detected platform: windows/$Arch (version: $Version)"
  Write-AeroInfo "Downloading $ArchiveName and $ChecksumsName..."

  Invoke-DownloadWithFallback -RelPath "$ReleasePrefix/$ArchiveName" -OutFile $ArchivePath -PreferredBase $BaseUrl
  Invoke-DownloadWithFallback -RelPath "$ReleasePrefix/$ChecksumsName" -OutFile $ChecksumsPath -PreferredBase $BaseUrl

  $ExpectedHash = $null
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

  if (-not $ExpectedHash) {
    throw "Could not find SHA256 checksum entry for $ArchiveName in $ChecksumsName."
  }

  $ActualHash = (Get-FileHash -Path $ArchivePath -Algorithm SHA256).Hash.ToLowerInvariant()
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
      Copy-Item -Path $Candidate -Destination (Join-Path $InstallDir $Bin) -Force
      $Installed++
    }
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
