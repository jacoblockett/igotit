$ErrorActionPreference = 'Stop'

$repo = if ($env:IGOTIT_REPO) { $env:IGOTIT_REPO } else { 'jacoblockett/igotit' }
$tag = if ($env:IGOTIT_VERSION) { $env:IGOTIT_VERSION } else { 'v1.0.0' }
$localAppData = if ($env:LOCALAPPDATA) { $env:LOCALAPPDATA } else { Join-Path $HOME 'AppData\Local' }
$binDir = Join-Path $localAppData 'Programs\igotit\bin'

function Add-ToUserPath {
    param([string]$Dir)
    $current = [Environment]::GetEnvironmentVariable('Path', 'User')
    $parts = @()
    if ($current) {
        $parts = @($current -split ';' | Where-Object { $_ -ne '' })
    }
    foreach ($p in $parts) {
        if ($p.TrimEnd('\', '/').Equals($Dir.TrimEnd('\', '/'), [System.StringComparison]::OrdinalIgnoreCase)) {
            return
        }
    }
    $parts += $Dir
    [Environment]::SetEnvironmentVariable('Path', ($parts -join ';'), 'User')
}

function Install-IgotitBinary {
    param([string]$SourceExe)
    New-Item -ItemType Directory -Path $binDir -Force | Out-Null
    $destExe = Join-Path $binDir 'igotit.exe'
    Copy-Item -LiteralPath $SourceExe -Destination $destExe -Force
    Add-ToUserPath -Dir $binDir
    Write-Host "Installed igotit to $destExe"
    Write-Host "Restart your terminal, then run 'igotit init' inside your project."
}

if ($PSScriptRoot) {
    $localIgotit = Join-Path $PSScriptRoot 'igotit.exe'
    $localSums = Join-Path $PSScriptRoot 'checksums.txt'
    if ((Test-Path -LiteralPath $localIgotit -PathType Leaf) -and (Test-Path -LiteralPath $localSums -PathType Leaf)) {
        $checks = @(Get-Content -LiteralPath $localSums | Where-Object { $_ -match '^[0-9a-f]{64}  igotit\.exe$' })
        if ($checks.Count -ne 1 -or
            (Get-FileHash -LiteralPath $localIgotit -Algorithm SHA256).Hash.ToLowerInvariant() -ne $checks[0].Substring(0, 64)) {
            throw 'igotit.exe checksum mismatch. Re-extract a complete trusted release archive.'
        }
        Install-IgotitBinary -SourceExe $localIgotit
        exit 0
    }
}

$rawArch = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
$arch = switch ($rawArch.ToUpperInvariant()) {
    'AMD64' { 'amd64' }
    'ARM64' { 'arm64' }
    default { throw "Unsupported Windows architecture: $rawArch" }
}

[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$archive = "igotit_${tag}_windows_${arch}.zip"
$baseUrl = "https://github.com/${repo}/releases/download/${tag}"
$tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("igotit-install-" + [System.Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $tmp | Out-Null

try {
    Write-Host "Downloading igotit ${tag} (windows/${arch})..."
    $archivePath = Join-Path $tmp $archive
    $sumsPath = Join-Path $tmp 'SHA256SUMS'
    Invoke-WebRequest -UseBasicParsing -Uri "${baseUrl}/${archive}" -OutFile $archivePath
    Invoke-WebRequest -UseBasicParsing -Uri "${baseUrl}/SHA256SUMS" -OutFile $sumsPath

    $pattern = "^[0-9a-f]{64}  " + [regex]::Escape($archive) + "$"
    $checks = @(Get-Content -LiteralPath $sumsPath | Where-Object { $_ -match $pattern })
    $actual = (Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($checks.Count -ne 1 -or $actual -ne $checks[0].Substring(0, 64)) {
        throw "Checksum mismatch for ${archive}."
    }

    $pkg = Join-Path $tmp 'pkg'
    Expand-Archive -LiteralPath $archivePath -DestinationPath $pkg -Force
    Install-IgotitBinary -SourceExe (Join-Path $pkg 'igotit.exe')
} finally {
    Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
}
