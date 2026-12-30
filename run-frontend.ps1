$ErrorActionPreference = 'Stop'
$root        = $PSScriptRoot
$frontendDir = Join-Path $root 'frontend'

Set-Location $frontendDir
if (-not (Test-Path (Join-Path $frontendDir 'node_modules'))) {
    Write-Host "Installing frontend dependencies ..."
    npm.cmd install --no-audit --no-fund
}

Write-Host "Starting React + TypeScript + MUI dev server on http://localhost:5173 ..."
npm.cmd run dev -- --host --port 5173
