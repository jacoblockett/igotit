$ErrorActionPreference = 'Stop'
$igiSetup = Join-Path $PSScriptRoot 'igi-setup.exe'
if (-not (Test-Path -LiteralPath $igiSetup -PathType Leaf)) {
    throw 'Extract the complete igotit release package, then run its install.ps1.'
}
$igiChecks = @(Get-Content -LiteralPath (Join-Path $PSScriptRoot 'checksums.txt') |
    Where-Object { $_ -match '^[0-9a-f]{64}  igi-setup\.exe$' })
if ($igiChecks.Count -ne 1 -or
    (Get-FileHash -LiteralPath $igiSetup -Algorithm SHA256).Hash.ToLowerInvariant() -ne $igiChecks[0].Substring(0, 64)) {
    throw 'Installer checksum mismatch. Re-extract a complete trusted release package.'
}
& $igiSetup @args
exit $LASTEXITCODE
