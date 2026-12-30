param(
    [switch]$KeepAlive
)

$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$root   = $PSScriptRoot
$devDir = Join-Path $root '.dev'
New-Item -ItemType Directory -Force -Path $devDir | Out-Null

# Stop any running Go (:8080) or React (:5173) dev processes before starting fresh
& (Join-Path $root 'stop-dev.ps1')

# 1. Verify PostgreSQL on localhost:5432 (postgres / admin) and ensure 'gobanking' DB exists
& (Join-Path $root 'run-db.ps1')

# 2. Launch Go Backend API on :8080 in background
$backendOut     = Join-Path $devDir 'backend-dev.out.log'
$backendErr     = Join-Path $devDir 'backend-dev.err.log'
$backendPidFile = Join-Path $devDir 'backend.pid'

$backendProc = Start-Process -FilePath 'powershell.exe' `
    -ArgumentList '-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', (Join-Path $root 'run-backend.ps1') `
    -WorkingDirectory $root `
    -WindowStyle Hidden `
    -PassThru `
    -RedirectStandardOutput $backendOut `
    -RedirectStandardError $backendErr

Set-Content -Path $backendPidFile -Value $backendProc.Id

# 3. Launch React Vite Dev Server on :5173 in background
$frontendOut     = Join-Path $devDir 'frontend-dev.out.log'
$frontendErr     = Join-Path $devDir 'frontend-dev.err.log'
$frontendPidFile = Join-Path $devDir 'frontend.pid'

$frontendProc = Start-Process -FilePath 'powershell.exe' `
    -ArgumentList '-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', (Join-Path $root 'run-frontend.ps1') `
    -WorkingDirectory $root `
    -WindowStyle Hidden `
    -PassThru `
    -RedirectStandardOutput $frontendOut `
    -RedirectStandardError $frontendErr

Set-Content -Path $frontendPidFile -Value $frontendProc.Id

Write-Host "Waiting for Go Backend (:8080) and React Vite Frontend (:5173) to become ready..."

$apiReady = $false
for ($i = 0; $i -lt 90; $i++) {
    Start-Sleep -Seconds 1
    try {
        $r = Invoke-RestMethod -Uri 'http://127.0.0.1:8080/readyz' -TimeoutSec 2
        if ($r.status -eq 'ready') {
            $apiReady = $true
            break
        }
    } catch {}
}

$uiReady = $false
for ($i = 0; $i -lt 45; $i++) {
    Start-Sleep -Milliseconds 500
    try {
        $resp = Invoke-WebRequest -UseBasicParsing -Uri 'http://localhost:5173' -TimeoutSec 2
        if ($resp.StatusCode -eq 200) {
            $uiReady = $true
            break
        }
    } catch {}
}

if (-not $apiReady) {
    Write-Host "Backend startup logs:"
    Get-Content $backendOut -Tail 30 -ErrorAction SilentlyContinue
    Get-Content $backendErr -Tail 30 -ErrorAction SilentlyContinue
    throw "Backend API did not become ready on http://127.0.0.1:8080"
}

if (-not $uiReady) {
    Write-Host "Frontend startup logs:"
    Get-Content $frontendOut -Tail 30 -ErrorAction SilentlyContinue
    Get-Content $frontendErr -Tail 30 -ErrorAction SilentlyContinue
    throw "Frontend Vite server did not become ready on http://localhost:5173"
}

Write-Host ""
Write-Host "=============================================================="
Write-Host " GoBanking is RUNNING directly from source code!"
Write-Host "--------------------------------------------------------------"
Write-Host " Frontend UI (React + MUI) : http://localhost:5173"
Write-Host " Backend REST API (Go/Gin) : http://localhost:8080/api/v1"
Write-Host " Swagger / OpenAPI Docs    : http://localhost:8080/swagger/index.html"
Write-Host " PostgreSQL Database       : localhost:5432/gobanking (user: postgres)"
Write-Host "--------------------------------------------------------------"
Write-Host " Stop dev servers anytime  : .\stop-dev.ps1"
Write-Host "=============================================================="

if ($KeepAlive) {
    while ($true) {
        Start-Sleep -Seconds 30
    }
}
