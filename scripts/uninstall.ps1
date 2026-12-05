param(
    [string]$InstallDir = '',
    [string]$DataDir = (Join-Path (Get-Location).Path '.cfip'),
    [switch]$PurgeData,
    [switch]$Yes
)
$ErrorActionPreference = 'Stop'
$installDirSpecified = -not [string]::IsNullOrWhiteSpace($InstallDir)
$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$principal = [Security.Principal.WindowsPrincipal]::new($identity)
$isAdministrator = $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
$DataDir = [IO.Path]::GetFullPath($DataDir)

if ($installDirSpecified) {
    $InstallDir = [IO.Path]::GetFullPath($InstallDir)
    $binary = Join-Path $InstallDir 'bin/edgepick.exe'
} elseif (Test-Path -LiteralPath (Join-Path $PSScriptRoot '../bin/edgepick.exe') -PathType Leaf) {
    $binary = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../bin/edgepick.exe'))
    $InstallDir = Split-Path (Split-Path $binary -Parent) -Parent
} else {
    $command = Get-Command edgepick.exe -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($command -and $command.Source) {
        $binary = [IO.Path]::GetFullPath($command.Source)
        $binDir = Split-Path $binary -Parent
        $InstallDir = Split-Path $binDir -Parent
    } else {
        $programs = if ($env:LOCALAPPDATA) { Join-Path $env:LOCALAPPDATA 'Programs' } else { Join-Path $HOME 'AppData/Local/Programs' }
        $InstallDir = Join-Path $programs 'EdgePick'
        if (-not (Test-Path -LiteralPath (Join-Path $InstallDir 'bin/edgepick.exe') -PathType Leaf) -and $env:ProgramFiles) {
            $InstallDir = Join-Path $env:ProgramFiles 'EdgePick'
        }
        $binary = Join-Path $InstallDir 'bin/edgepick.exe'
    }
}
$binDir = Split-Path $binary -Parent
$InstallDir = [IO.Path]::GetFullPath($InstallDir)
if (-not (Test-Path -LiteralPath $binary -PathType Leaf)) { throw "EdgePick binary not found: $binary" }

function Assert-PlainPath([string]$Path) {
    $item = Get-Item -LiteralPath $Path -Force
    while ($null -ne $item) {
        if ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw "Refusing to remove a symbolic-link or junction path: $Path" }
        if ($item -is [IO.DirectoryInfo]) { $item = $item.Parent } else { $item = $item.Directory }
    }
}
Assert-PlainPath $binary

$dataReal = $null
if ($PurgeData) {
    if (-not (Test-Path -LiteralPath $DataDir -PathType Container)) { throw "Data directory does not exist: $DataDir" }
    Assert-PlainPath $DataDir
    $dataReal = (Resolve-Path -LiteralPath $DataDir).Path.TrimEnd([char[]]@([char]92, [char]47))
    if (-not (Test-Path -LiteralPath (Join-Path $dataReal 'config.json') -PathType Leaf)) { throw "Refusing to purge a directory without config.json: $dataReal" }
    Assert-PlainPath (Join-Path $dataReal 'config.json')
    $pending = [Collections.Generic.Stack[IO.DirectoryInfo]]::new()
    $pending.Push((Get-Item -LiteralPath $dataReal -Force))
    while ($pending.Count -gt 0) {
        foreach ($entry in $pending.Pop().GetFileSystemInfos()) {
            if ($entry.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw "Refusing to purge linked data: $($entry.FullName)" }
            if ($entry -is [IO.DirectoryInfo]) { $pending.Push($entry) }
        }
    }
    $root = [IO.Path]::GetPathRoot($dataReal).TrimEnd([char[]]@([char]92, [char]47))
    if ($dataReal.TrimEnd([char[]]@([char]92, [char]47)) -eq $root) { throw 'Refusing to purge a filesystem root.' }
    if ([string]::Equals($dataReal, $HOME.TrimEnd([char[]]@([char]92, [char]47)), [StringComparison]::OrdinalIgnoreCase)) { throw 'Refusing to purge the home directory.' }
    $installReal = [IO.Path]::GetFullPath($binDir).TrimEnd([char[]]@([char]92, [char]47))
    if ($dataReal.StartsWith($installReal + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase) -or
        $installReal.StartsWith($dataReal + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase) -or
        [string]::Equals($dataReal, $installReal, [StringComparison]::OrdinalIgnoreCase)) {
        throw 'Refusing to purge a directory that overlaps the program bin directory.'
    }
    if (-not $Yes) {
        $answer = Read-Host "Permanently delete EdgePick data at $dataReal? Type YES to continue"
        if ($answer -cne 'YES') { throw 'Data purge cancelled.' }
    }
}

& $binary --data-dir $DataDir status *> $null
if ($LASTEXITCODE -eq 0) {
    & $binary --data-dir $DataDir stop
    if ($LASTEXITCODE -ne 0) { throw 'Could not stop the EdgePick service; installation was left untouched.' }
} elseif (Test-Path -LiteralPath (Join-Path $DataDir 'instance.json')) {
    throw 'An instance record exists but the service is unreachable; refusing to remove the binary.'
}

Remove-Item -LiteralPath $binary -Force
$programs = if ($env:LOCALAPPDATA) { Join-Path $env:LOCALAPPDATA 'Programs' } else { Join-Path $HOME 'AppData/Local/Programs' }
$defaultBins = @((Join-Path $programs 'EdgePick/bin'))
if ($env:ProgramFiles) { $defaultBins += Join-Path $env:ProgramFiles 'EdgePick/bin' }
# Custom prefixes may be shared by other programs; the installer never adds them to PATH.
$removePathEntry = @($defaultBins | Where-Object { [string]::Equals([IO.Path]::GetFullPath($_).TrimEnd([char[]]@([char]92, [char]47)), $binDir.TrimEnd([char[]]@([char]92, [char]47)), [StringComparison]::OrdinalIgnoreCase) }).Count -gt 0
if ($removePathEntry) {
    $scopes = @([EnvironmentVariableTarget]::User)
    if ($isAdministrator) { $scopes += [EnvironmentVariableTarget]::Machine }
    foreach ($scope in $scopes) {
        $path = [Environment]::GetEnvironmentVariable('Path', $scope)
        if (-not (($path -split ';') | Where-Object { [string]::Equals($_.TrimEnd([char[]]@([char]92, [char]47)), $binDir.TrimEnd([char[]]@([char]92, [char]47)), [StringComparison]::OrdinalIgnoreCase) })) { continue }
        $entries = @($path -split ';' | Where-Object { $_ -and -not [string]::Equals($_.TrimEnd([char[]]@([char]92, [char]47)), $binDir.TrimEnd([char[]]@([char]92, [char]47)), [StringComparison]::OrdinalIgnoreCase) })
        [Environment]::SetEnvironmentVariable('Path', ($entries -join ';'), $scope)
    }
    $env:Path = (($env:Path -split ';' | Where-Object { $_ -and -not [string]::Equals($_.TrimEnd([char[]]@([char]92, [char]47)), $binDir.TrimEnd([char[]]@([char]92, [char]47)), [StringComparison]::OrdinalIgnoreCase) }) -join ';')
}
Write-Output "Removed EdgePick binary: $binary"
if ($PurgeData) {
    Remove-Item -LiteralPath $dataReal -Recurse -Force
    Write-Output "Removed EdgePick data: $dataReal"
} else {
    Write-Output "Kept EdgePick data: $DataDir"
}
exit 0
