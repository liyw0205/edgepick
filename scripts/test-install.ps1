param([Parameter(Mandatory=$true)][string]$Archive)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.IO.Compression.FileSystem
$Archive = [IO.Path]::GetFullPath($Archive)
$testRoot = Join-Path ([IO.Path]::GetTempPath()) ('edgepick-installer-' + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $testRoot | Out-Null
$installer = Join-Path $PSScriptRoot 'install.ps1'
function Invoke-RestMethod { param($Uri, $Headers) return @{ tag_name = $env:EDGEPICK_FIXTURE_VERSION } }
function Invoke-WebRequest {
    param($Uri, $Headers, $OutFile)
    $name = ([Uri]$Uri).Segments[-1]
    Copy-Item (Join-Path $env:EDGEPICK_FIXTURE_DIR $name) $OutFile
}
try {
    $zip = [IO.Compression.ZipFile]::OpenRead($Archive)
    $reader = [IO.StreamReader]::new($zip.GetEntry('VERSION').Open())
    try { $env:EDGEPICK_FIXTURE_VERSION = $reader.ReadToEnd().Trim() } finally { $reader.Dispose(); $zip.Dispose() }
    foreach ($scenario in @('success', 'checksum', 'traversal', 'duplicate', 'start-failure')) {
        $fixture = Join-Path $testRoot $scenario
        $install = Join-Path $fixture 'install space'
        $data = Join-Path $fixture '.cfip'
        New-Item -ItemType Directory -Path $fixture,$data | Out-Null
        $assetName = Split-Path $Archive -Leaf
        $package = Join-Path $fixture $assetName
        Copy-Item $Archive $package
        if ($scenario -eq 'traversal' -or $scenario -eq 'duplicate') {
            $zip = [IO.Compression.ZipFile]::Open($package, [IO.Compression.ZipArchiveMode]::Update)
            try {
                $name = if ($scenario -eq 'traversal') { '../outside' } else { 'VERSION' }
                $entry = $zip.CreateEntry($name)
                $writer = [IO.StreamWriter]::new($entry.Open())
                try { $writer.Write('invalid fixture') } finally { $writer.Dispose() }
            } finally { $zip.Dispose() }
        }
        $hash = (Get-FileHash -Algorithm SHA256 $package).Hash.ToLowerInvariant()
        if ($scenario -eq 'checksum') { $hash = '0' * 64 }
        [IO.File]::WriteAllText((Join-Path $fixture 'SHA256SUMS'), "$hash  $assetName`n", [Text.UTF8Encoding]::new($false))
        $sentinel = Join-Path $data 'config.json'
        $sentinelText = if ($scenario -eq 'start-failure') { '{"schemaVersion":999}' } else { '{"preserve":"fixture"}' }
        [IO.File]::WriteAllText($sentinel, $sentinelText, [Text.UTF8Encoding]::new($false))
        $env:EDGEPICK_FIXTURE_DIR = $fixture
        for ($attempt = 0; $attempt -lt 2; $attempt++) {
            $failed = $false
            try { & $installer -InstallDir $install -DataDir $data -Version $env:EDGEPICK_FIXTURE_VERSION -Start:($scenario -eq 'start-failure') } catch { $failed = $true }
            if ($scenario -eq 'success' -and $failed) { throw "Valid install failed on attempt $attempt" }
            if ($scenario -ne 'success' -and -not $failed) { throw "Invalid $scenario install succeeded" }
            if ([IO.File]::ReadAllText($sentinel) -ne $sentinelText) { throw 'Runtime data changed' }
        }
        Write-Output "PowerShell installer fixture passed: $scenario"
    }
} finally {
    Get-ChildItem $testRoot -Filter instance.json -Recurse -ErrorAction SilentlyContinue | ForEach-Object {
        $record = Get-Content $_.FullName -Raw | ConvertFrom-Json
        Stop-Process -Id $record.pid -Force -ErrorAction SilentlyContinue
    }
    Remove-Item Env:EDGEPICK_FIXTURE_DIR, Env:EDGEPICK_FIXTURE_VERSION -ErrorAction SilentlyContinue
    Remove-Item -Recurse -Force $testRoot
}
# Expected native startup failures must not become the fixture's exit status.
exit 0
