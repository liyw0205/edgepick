param(
    [string]$InstallDir = (Get-Location).Path,
    [string]$DataDir = (Join-Path (Get-Location).Path '.cfip'),
    [string]$Version = '',
    [switch]$Start
)
$ErrorActionPreference = 'Stop'
$repo = 'liyw0205/edgepick'

if ([Runtime.InteropServices.RuntimeInformation]::ProcessArchitecture -eq [Runtime.InteropServices.Architecture]::X64) {
    $target = 'windows-amd64'
} elseif ([Runtime.InteropServices.RuntimeInformation]::ProcessArchitecture -eq [Runtime.InteropServices.Architecture]::Arm64) {
    $target = 'windows-arm64'
} else {
    throw 'Only Windows amd64 and arm64 are supported.'
}
if ($Version -and $Version -notmatch '^v[0-9A-Za-z.+-]{1,63}$') { throw 'Invalid release tag.' }
$api = if ($Version) { "https://api.github.com/repos/$repo/releases/tags/$Version" } else { "https://api.github.com/repos/$repo/releases/latest" }
$headers = @{ 'Accept' = 'application/vnd.github+json'; 'User-Agent' = 'EdgePick-installer' }
$release = Invoke-RestMethod -Uri $api -Headers $headers
if ($release.tag_name -notmatch '^v[0-9A-Za-z.+-]{1,63}$' -or ($Version -and $release.tag_name -ne $Version)) { throw 'Invalid or mismatched release tag.' }
$asset = "edgepick-$target.zip"
$base = "https://github.com/$repo/releases/download/$($release.tag_name)"
$tmp = Join-Path ([IO.Path]::GetTempPath()) ([Guid]::NewGuid().ToString('N'))
$stage = Join-Path $tmp 'edgepick.exe'
$destination = Join-Path (Join-Path $InstallDir 'bin') 'edgepick.exe'
New-Item -ItemType Directory -Path $tmp -Force | Out-Null
try {
    Invoke-WebRequest -Uri "$base/SHA256SUMS" -Headers $headers -OutFile (Join-Path $tmp 'SHA256SUMS')
    Invoke-WebRequest -Uri "$base/$asset" -Headers $headers -OutFile (Join-Path $tmp $asset)
    $sumLine = Get-Content (Join-Path $tmp 'SHA256SUMS') | Where-Object { $_ -match "^([0-9a-fA-F]{64})\s+\*?$([regex]::Escape($asset))$" } | Select-Object -First 1
    if (-not $sumLine -or $sumLine -notmatch '^([0-9a-fA-F]{64})') { throw 'No valid checksum entry for this platform.' }
    $expected = $Matches[1].ToLowerInvariant()
    $actual = (Get-FileHash -Algorithm SHA256 (Join-Path $tmp $asset)).Hash.ToLowerInvariant()
    if ($actual -ne $expected) { throw 'Release checksum mismatch.' }

    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $zip = [IO.Compression.ZipFile]::OpenRead((Join-Path $tmp $asset))
    try {
        $exeEntry = $zip.GetEntry('bin/edgepick.exe')
        $versionEntry = $zip.GetEntry('VERSION')
        if (-not $exeEntry -or -not $versionEntry) { throw 'Release package is missing required files.' }
        $input = $exeEntry.Open(); $output = [IO.File]::Create($stage)
        try { $input.CopyTo($output) } finally { $input.Dispose(); $output.Dispose() }
    } finally { $zip.Dispose() }

    $reported = (& $stage version --json | ConvertFrom-Json)
    $expectedTarget = if ($target -eq 'windows-amd64') { 'windows-amd64' } else { 'windows-arm64' }
    if ($reported.version -ne $release.tag_name -or $reported.target -ne $expectedTarget) { throw 'Binary target/version verification failed.' }
    $binDir = Split-Path $destination -Parent
    New-Item -ItemType Directory -Path $binDir -Force | Out-Null
    $backup = Join-Path $tmp 'previous.exe'
    if (Test-Path $destination) { Copy-Item $destination $backup }
    Move-Item -Force $stage $destination
    try {
        $local = (& $destination version --json | ConvertFrom-Json)
        if ($local.version -ne $release.tag_name -or $local.target -ne $expectedTarget) { throw 'Installed binary failed its startup check.' }
        if ($Start) { & $destination --data-dir $DataDir start; if ($LASTEXITCODE -ne 0) { throw 'Service startup failed.' } }
    } catch {
        if (Test-Path $backup) { Copy-Item -Force $backup $destination } else { Remove-Item -Force $destination }
        throw 'Install/start failed; the previous binary was restored and data was left untouched.'
    }
    Write-Output "Installed EdgePick $($release.tag_name) ($target) at $destination"
    Write-Output "Data directory: $DataDir"
} finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
