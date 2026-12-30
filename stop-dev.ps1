$ErrorActionPreference = 'SilentlyContinue'
$root   = $PSScriptRoot
$devDir = Join-Path $root '.dev'

function Stop-ProcessTree([int]$ParentPid) {
    if ($ParentPid -le 0) { return }
    Get-CimInstance Win32_Process -Filter "ParentProcessId = $ParentPid" | ForEach-Object {
        Stop-ProcessTree -ParentPid $_.ProcessId
    }
    Stop-Process -Id $ParentPid -Force -ErrorAction SilentlyContinue
}

foreach ($pidFile in @('backend.pid', 'frontend.pid')) {
    $full = Join-Path $devDir $pidFile
    if (Test-Path $full) {
        $rawPid = (Get-Content $full -Raw).Trim()
        if ($rawPid -match '^\d+$') {
            Stop-ProcessTree -ParentPid ([int]$rawPid)
        }
        Remove-Item $full -Force -ErrorAction SilentlyContinue
    }
}

foreach ($port in @(8080, 5173)) {
    $conns = Get-NetTCPConnection -LocalPort $port -State Listen -ErrorAction SilentlyContinue
    foreach ($c in $conns) {
        if ($c.OwningProcess -gt 4) {
            Stop-Process -Id $c.OwningProcess -Force -ErrorAction SilentlyContinue
        }
    }
}

Write-Host "Stopped GoBanking Frontend (:5173) and Backend (:8080) dev servers."
