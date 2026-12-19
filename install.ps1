param(
    [string]$Version = "latest"
)

$ErrorActionPreference = "Stop"
$Repository = "quadigen/Infrared"
$Architecture = [System.Runtime.InteropServices.RuntimeInformation]::ProcessArchitecture.ToString().ToLowerInvariant()

switch ($Architecture) {
    "x64" { $Asset = "infrared-windows-amd64.tar.gz" }
    "arm64" { $Asset = "infrared-windows-arm64.tar.gz" }
    default { throw "Unsupported Windows architecture: $Architecture" }
}
if ($Version -eq "latest") {
    $BaseUrl = "https://github.com/$Repository/releases/latest/download"
} else {
    if ($Version -notmatch '^v') { $Version = "v$Version" }
    if ($Version -notmatch '^v[A-Za-z0-9._-]+$') { throw "Invalid release version: $Version" }
    $BaseUrl = "https://github.com/$Repository/releases/download/$Version"
}

$TempDirectory = Join-Path ([System.IO.Path]::GetTempPath()) ("infrared-install-" + [guid]::NewGuid())
$InstallDirectory = Join-Path $env:LOCALAPPDATA "Programs/Infrared"
$BackupDirectory = "$InstallDirectory.backup"
$StageDirectory = Join-Path $TempDirectory "runtime"

try {
    New-Item -ItemType Directory -Path $TempDirectory, $StageDirectory -Force | Out-Null

    Write-Host "Downloading Infrared ($Asset)..."
    Invoke-WebRequest -Uri "$BaseUrl/$Asset" -OutFile (Join-Path $TempDirectory $Asset)
    Invoke-WebRequest -Uri "$BaseUrl/SHA256SUMS" -OutFile (Join-Path $TempDirectory "SHA256SUMS")

    $ChecksumLine = Get-Content (Join-Path $TempDirectory "SHA256SUMS") |
        Where-Object { $_ -match "^([a-fA-F0-9]{64})\s+\*?$([regex]::Escape($Asset))$" } |
        Select-Object -First 1
    if (-not $ChecksumLine) { throw "Release checksum is missing for $Asset." }
    $ExpectedHash = ([regex]::Match($ChecksumLine, '^[a-fA-F0-9]{64}')).Value.ToLowerInvariant()
    $ActualHash = (Get-FileHash (Join-Path $TempDirectory $Asset) -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($ExpectedHash -ne $ActualHash) { throw "Checksum verification failed for $Asset." }

    $Tar = Get-Command "tar.exe" -ErrorAction SilentlyContinue
    if (-not $Tar) { throw "Windows tar.exe is required (included with supported Windows 10/11 installations)." }
    & $Tar.Source -xzf (Join-Path $TempDirectory $Asset) -C $StageDirectory
    if ($LASTEXITCODE -ne 0) { throw "Could not extract the Infrared runtime archive." }

    $Runtime = Join-Path $StageDirectory "infrared.exe"
    if (-not (Test-Path $Runtime -PathType Leaf)) { throw "Release archive does not contain infrared.exe." }

    if (Test-Path $BackupDirectory) { Remove-Item $BackupDirectory -Recurse -Force }
    if (Test-Path $InstallDirectory) { Move-Item $InstallDirectory $BackupDirectory }
    try {
        New-Item -ItemType Directory -Path (Split-Path $InstallDirectory -Parent) -Force | Out-Null
        Move-Item $StageDirectory $InstallDirectory
    } catch {
        if (Test-Path $BackupDirectory) { Move-Item $BackupDirectory $InstallDirectory }
        throw
    }
    if (Test-Path $BackupDirectory) { Remove-Item $BackupDirectory -Recurse -Force }

    $UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
    $PathEntries = @($UserPath -split ";" | Where-Object { $_ })
    if ($PathEntries -notcontains $InstallDirectory) {
        $NewUserPath = (@($PathEntries) + $InstallDirectory) -join ";"
        [Environment]::SetEnvironmentVariable("Path", $NewUserPath, "User")
    }
    if (($env:Path -split ";") -notcontains $InstallDirectory) {
        $env:Path = "$InstallDirectory;$env:Path"
    }

    Write-Host "Infrared was installed successfully."
    Write-Host "Runtime: $InstallDirectory\infrared.exe"
    Write-Host "Open a new terminal, then run: infrared.exe path\to\script.luau"
} finally {
    if (Test-Path $TempDirectory) { Remove-Item $TempDirectory -Recurse -Force }
}
