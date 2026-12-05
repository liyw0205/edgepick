param(
    [string]$InstallDir = '',
    [string]$DataDir = (Join-Path (Get-Location).Path '.cfip'),
    [string]$Version = '',
    [switch]$Start
)
$ErrorActionPreference = 'Stop'
$repo = 'liyw0205/edgepick'
$installDirSpecified = -not [string]::IsNullOrWhiteSpace($InstallDir)
$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$principal = [Security.Principal.WindowsPrincipal]::new($identity)
$isAdministrator = $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $installDirSpecified) {
    if ($isAdministrator) {
        $InstallDir = Join-Path $env:ProgramFiles 'EdgePick'
    } else {
        $programs = if ($env:LOCALAPPDATA) { Join-Path $env:LOCALAPPDATA 'Programs' } else { Join-Path $HOME 'AppData/Local/Programs' }
        $InstallDir = Join-Path $programs 'EdgePick'
    }
}
$InstallDir = [IO.Path]::GetFullPath($InstallDir)
$DataDir = [IO.Path]::GetFullPath($DataDir)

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
$binDir = Join-Path $InstallDir 'bin'
$destination = Join-Path $binDir 'edgepick.exe'
if (Test-Path $destination) {
    & $destination --data-dir $DataDir status *> $null
    if ($LASTEXITCODE -eq 0) { throw 'Service is running. Use edgepick update install, or stop it before reinstalling.' }
}
New-Item -ItemType Directory -Path $tmp -Force | Out-Null
try {
    Invoke-WebRequest -Uri "$base/SHA256SUMS" -Headers $headers -OutFile (Join-Path $tmp 'SHA256SUMS')
    Invoke-WebRequest -Uri "$base/$asset" -Headers $headers -OutFile (Join-Path $tmp $asset)
    $sumLines = @(Get-Content (Join-Path $tmp 'SHA256SUMS') | Where-Object { $_ -match "^([0-9a-fA-F]{64})\s+\*?$([regex]::Escape($asset))$" })
    if ($sumLines.Count -ne 1) { throw 'Missing or duplicate platform checksum.' }
    $sumLine = $sumLines[0]
    if (-not $sumLine -or $sumLine -notmatch '^([0-9a-fA-F]{64})') { throw 'No valid checksum entry for this platform.' }
    $expected = $Matches[1].ToLowerInvariant()
    $actual = (Get-FileHash -Algorithm SHA256 (Join-Path $tmp $asset)).Hash.ToLowerInvariant()
    if ($actual -ne $expected) { throw 'Release checksum mismatch.' }

    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $zip = [IO.Compression.ZipFile]::OpenRead((Join-Path $tmp $asset))
    try {
        $seen = @{}
        foreach ($entry in $zip.Entries) {
            $name = $entry.FullName
            if ($seen.ContainsKey($name) -or $name -match '(^/|\\|:|(^|/)\.\.(/|$))' -or $name -notmatch '^(bin/|scripts/|licenses/|bin/edgepick\.exe|VERSION|README\.md|LICENSE|THIRD_PARTY_NOTICES\.md|config\.example\.json|scripts/(install|update|uninstall|start|stop|restart)\.ps1|licenses/[^\r\n]+)$') { throw "Unsafe package entry: $name" }
            $seen[$name] = $true
            if ($entry.Length -gt 134217728) { throw 'Package entry exceeds size limit.' }
            if ((($entry.ExternalAttributes -shr 16) -band 0xF000) -eq 0xA000) { throw 'Symbolic links are not allowed.' }
        }
        $exeEntry = $zip.GetEntry('bin/edgepick.exe')
        $versionEntry = $zip.GetEntry('VERSION')
        if (-not $exeEntry -or -not $versionEntry) { throw 'Release package is missing required files.' }
        $reader = [IO.StreamReader]::new($versionEntry.Open())
        try { if ($reader.ReadToEnd().Trim() -ne $release.tag_name) { throw 'Package VERSION does not match the release.' } } finally { $reader.Dispose() }
        $input = $exeEntry.Open(); $output = [IO.File]::Create($stage)
        try { $input.CopyTo($output) } finally { $input.Dispose(); $output.Dispose() }
    } finally { $zip.Dispose() }

    $reported = (& $stage version --json | ConvertFrom-Json)
    $expectedTarget = if ($target -eq 'windows-amd64') { 'windows-amd64' } else { 'windows-arm64' }
    if ($reported.version -ne $release.tag_name -or $reported.target -ne $expectedTarget) { throw 'Binary target/version verification failed.' }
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
    if (-not $installDirSpecified) {
        $scope = if ($isAdministrator) { [EnvironmentVariableTarget]::Machine } else { [EnvironmentVariableTarget]::User }
        $path = [Environment]::GetEnvironmentVariable('Path', $scope)
        $entries = @($path -split ';' | Where-Object { $_ })
        if (-not ($entries | Where-Object { [string]::Equals($_.TrimEnd('\'), $binDir.TrimEnd('\'), [StringComparison]::OrdinalIgnoreCase) })) {
            $updatedPath = (@($entries) + $binDir) -join ';'
            [Environment]::SetEnvironmentVariable('Path', $updatedPath, $scope)
        }
        if (-not (($env:Path -split ';') | Where-Object { [string]::Equals($_.TrimEnd('\'), $binDir.TrimEnd('\'), [StringComparison]::OrdinalIgnoreCase) })) {
            $env:Path = "$binDir;$env:Path"
        }
        Write-Output "Added $binDir to the $($scope.ToString().ToLowerInvariant()) PATH. Open a new terminal to use edgepick.exe."
    }
    Write-Output "Installed EdgePick $($release.tag_name) ($target) at $destination"
    Write-Output "Data directory: $DataDir"
} finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
