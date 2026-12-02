param([string]$DataDir = (Join-Path (Get-Location).Path '.cfip'))
& (Join-Path (Split-Path $PSScriptRoot -Parent) 'bin/edgepick.exe') --data-dir $DataDir restart
exit $LASTEXITCODE
