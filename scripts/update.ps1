param(
    [string]$InstallDir = '',
    [string]$DataDir = (Join-Path (Get-Location).Path '.cfip'),
    [string]$Version = '',
    [string]$Source = 'direct'
)
$ErrorActionPreference = 'Stop'
$DataDir = [IO.Path]::GetFullPath($DataDir)

if ($InstallDir) {
    $binary = Join-Path ([IO.Path]::GetFullPath($InstallDir)) 'bin/edgepick.exe'
} elseif (Test-Path -LiteralPath (Join-Path $PSScriptRoot '../bin/edgepick.exe') -PathType Leaf) {
    $binary = Join-Path $PSScriptRoot '../bin/edgepick.exe'
} else {
    $command = Get-Command edgepick.exe -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($command -and $command.Source) {
        $binary = $command.Source
    } else {
        $programs = if ($env:LOCALAPPDATA) { Join-Path $env:LOCALAPPDATA 'Programs' } else { Join-Path $HOME 'AppData/Local/Programs' }
        $binary = Join-Path $programs 'EdgePick/bin/edgepick.exe'
        if (-not (Test-Path -LiteralPath $binary -PathType Leaf) -and $env:ProgramFiles) {
            $binary = Join-Path $env:ProgramFiles 'EdgePick/bin/edgepick.exe'
        }
    }
}
$binary = [IO.Path]::GetFullPath($binary)
if (-not (Test-Path -LiteralPath $binary -PathType Leaf)) { throw "EdgePick binary not found: $binary" }

$arguments = @('--data-dir', $DataDir, 'update', 'install')
if ($Version) { $arguments += @('--version', $Version) }
if ($Source -and $Source -ne 'direct') { $arguments += @('--source', $Source) }
& $binary @arguments
exit $LASTEXITCODE
