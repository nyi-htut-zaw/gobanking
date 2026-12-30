$ErrorActionPreference = 'Stop'
$root   = $PSScriptRoot
$devDir = Join-Path $root '.dev'
$oldPgData = Join-Path $devDir 'pgdata'

# Locate PostgreSQL client binaries (psql / createdb / pg_isready)
$pgBin = $null
if (Get-Command psql.exe -ErrorAction SilentlyContinue) {
    $pgBin = Split-Path (Get-Command psql.exe).Source -Parent
} else {
    $candidates = Get-ChildItem 'C:\Program Files\PostgreSQL' -Directory -ErrorAction SilentlyContinue |
        Sort-Object Name -Descending
    foreach ($dir in $candidates) {
        $binCandidate = Join-Path $dir.FullName 'bin'
        if (Test-Path (Join-Path $binCandidate 'psql.exe')) {
            $pgBin = $binCandidate
            break
        }
    }
}

if (-not $pgBin) {
    throw "PostgreSQL client binaries (psql.exe) were not found."
}

# Stop old .dev\pgdata (5433) cluster if still active from previous setup
if (Test-Path (Join-Path $oldPgData 'postmaster.pid')) {
    cmd.exe /c "`"$pgBin\pg_ctl.exe`" -D `"$oldPgData`" -m fast -w stop >nul 2>&1"
}

$pgHost = if ($env:POSTGRES_HOST) { $env:POSTGRES_HOST } else { 'localhost' }
$pgPort = if ($env:POSTGRES_PORT) { $env:POSTGRES_PORT } else { '5432' }
$pgUser = if ($env:POSTGRES_USER) { $env:POSTGRES_USER } else { 'postgres' }
$pgPass = if ($env:POSTGRES_PASSWORD) { $env:POSTGRES_PASSWORD } else { 'admin' }
$pgDB   = if ($env:POSTGRES_DB) { $env:POSTGRES_DB } else { 'gobanking' }

$env:PGPASSWORD = $pgPass

& "$pgBin\pg_isready.exe" -h $pgHost -p $pgPort -U $pgUser -q
if ($LASTEXITCODE -ne 0) {
    throw "PostgreSQL is not reachable at ${pgHost}:${pgPort} (user: ${pgUser}). Please ensure your PostgreSQL service is running."
}

$exists = & "$pgBin\psql.exe" -w -h $pgHost -p $pgPort -U $pgUser -d postgres -tAc "SELECT 1 FROM pg_database WHERE datname = '$pgDB'"
if ($LASTEXITCODE -ne 0) {
    throw "Failed to authenticate to PostgreSQL at ${pgHost}:${pgPort} with user '${pgUser}'."
}

if ("$exists".Trim() -ne '1') {
    Write-Host "Creating database '$pgDB' on ${pgHost}:${pgPort} ..."
    & "$pgBin\createdb.exe" -w -h $pgHost -p $pgPort -U $pgUser $pgDB
    if ($LASTEXITCODE -ne 0) {
        throw "Failed to create database '$pgDB' on ${pgHost}:${pgPort}."
    }
}

Write-Host "PostgreSQL verified at postgres://${pgUser}:****@${pgHost}:${pgPort}/${pgDB}?sslmode=disable"
