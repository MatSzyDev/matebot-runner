# MateBot Runner installer for Windows (PowerShell 5+).
# Usage:
#   irm https://raw.githubusercontent.com/MatSzyDev/matebot-runner/main/install.ps1 | iex
#   .\install.ps1 -Url https://bot.matebot.eu -Token mbnode_...
param(
    [string]$Url = "",
    [string]$Token = "",
    [string]$Name = ""
)

$ErrorActionPreference = "Stop"
$repo = "MatSzyDev/matebot-runner"
$baseUrl = "https://github.com/$repo/releases/latest/download"
$archive = "matebot-runner_windows_amd64.zip"
$installDir = Join-Path $env:LOCALAPPDATA "matebot-runner"
$tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("matebot-runner-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $tmp -Force | Out-Null

try {
    Write-Host "Downloading $archive..."
    $zipPath = Join-Path $tmp $archive
    $sumPath = Join-Path $tmp "checksums.txt"
    Invoke-WebRequest -UseBasicParsing -Uri "$baseUrl/$archive" -OutFile $zipPath
    Invoke-WebRequest -UseBasicParsing -Uri "$baseUrl/checksums.txt" -OutFile $sumPath

    $line = Get-Content $sumPath | Where-Object { $_ -match [regex]::Escape($archive) } | Select-Object -First 1
    if (-not $line) { throw "Checksum for $archive not found." }
    $expected = ($line -split '\s+')[0].ToLower()
    $actual = (Get-FileHash -Algorithm SHA256 -Path $zipPath).Hash.ToLower()
    if ($expected -ne $actual) { throw "Checksum mismatch." }

    if (Test-Path $installDir) { Remove-Item -Recurse -Force $installDir }
    New-Item -ItemType Directory -Path $installDir -Force | Out-Null
    Expand-Archive -Path $zipPath -DestinationPath $installDir -Force

    $exe = Join-Path $installDir "matebot-runner.exe"
    if (-not (Test-Path $exe)) { throw "matebot-runner.exe not found after extraction." }

    $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
    if (($userPath -split ';') -notcontains $installDir) {
        [Environment]::SetEnvironmentVariable("Path", "$userPath;$installDir", "User")
        Write-Host "Added $installDir to your user PATH. Open a new terminal to use matebot-runner."
    }
    $env:Path = "$env:Path;$installDir"
    Write-Host "Installed: $exe"

    if ($Url -and $Token) {
        $initArgs = @("init", "--url", $Url, "--token", $Token)
        if ($Name) { $initArgs += @("--name", $Name) }
        & $exe @initArgs
        Write-Host "Next: matebot-runner start"
    } else {
        Write-Host "Next: matebot-runner init --url https://bot.matebot.eu --token mbnode_..."
    }
    Write-Host "Background task: matebot-runner service install"
}
finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
