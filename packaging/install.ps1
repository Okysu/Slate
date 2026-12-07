# PowerShell installer for git-slate CLI (user-level directory, supports intranet mirror).
param(
    [Parameter(Mandatory=$true)][string]$Version,
    [string]$BaseUrl = $env:GIT_SLATE_BASE_URL,
    [string]$InstallDir = "$env:LOCALAPPDATA\git-slate\bin"
)

$ErrorActionPreference = "Stop"
if ([string]::IsNullOrWhiteSpace($BaseUrl)) {
    $BaseUrl = "https://github.com/git-slate/git-slate/releases/download"
}

$arch = if ([Environment]::Is64BitOperatingSystem) { "amd64" } else { "386" }
if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { $arch = "arm64" }

$verNoV = $Version.TrimStart("v")
$archive = "git-slate-cli_${verNoV}_windows_${arch}.zip"
$tmp = Join-Path ([IO.Path]::GetTempPath()) ("git-slate-" + [Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $tmp | Out-Null

try {
    $zipPath = Join-Path $tmp $archive
    $sumPath = Join-Path $tmp "checksums.txt"
    Invoke-WebRequest -Uri "$BaseUrl/$Version/$archive" -OutFile $zipPath
    Invoke-WebRequest -Uri "$BaseUrl/$Version/checksums.txt" -OutFile $sumPath

    $line = Get-Content $sumPath | Where-Object { $_ -match "\s$([regex]::Escape($archive))$" } | Select-Object -First 1
    if ($line) {
        $expected = ($line -split "\s+")[0].ToLower()
        $actual = (Get-FileHash -Path $zipPath -Algorithm SHA256).Hash.ToLower()
        if ($expected -ne $actual) {
            throw "SHA256 mismatch: expected=$expected actual=$actual"
        }
    }

    Expand-Archive -Path $zipPath -DestinationPath $tmp -Force
    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
    Copy-Item (Join-Path $tmp "git-slate.exe") (Join-Path $InstallDir "git-slate.exe") -Force
    Get-ChildItem $tmp -Filter "git-slate.*.html" | Copy-Item -Destination $InstallDir -Force

    $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
    if (-not ($userPath -split ";" | Where-Object { $_ -eq $InstallDir })) {
        $newPath = if ([string]::IsNullOrEmpty($userPath)) { $InstallDir } else { "$userPath;$InstallDir" }
        [Environment]::SetEnvironmentVariable("Path", $newPath, "User")
        Write-Host "Added $InstallDir to user PATH. Reopen your terminal to run 'git slate'."
    }
    Write-Host "Installed git-slate to $InstallDir\git-slate.exe"
} finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
