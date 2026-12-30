$ErrorActionPreference = 'Stop'
$root   = $PSScriptRoot
$devDir = Join-Path $root '.dev'

# Configure Go toolchain (uses system Go if installed, otherwise portable .dev\go)
if (-not (Get-Command go.exe -ErrorAction SilentlyContinue)) {
    $portableGo = Join-Path $devDir 'go\bin\go.exe'
    if (-not (Test-Path $portableGo)) {
        throw "Go SDK not found on PATH or in .dev\go\bin\go.exe"
    }
    $env:GOROOT  = Join-Path $devDir 'go'
    $env:GOPATH  = Join-Path $devDir 'gopath'
    $env:GOCACHE = Join-Path $devDir 'gocache'
    $env:PATH    = "$($env:GOROOT)\bin;$($env:GOPATH)\bin;$env:PATH"
}

# Verify localhost:5432 (postgres / admin) and ensure 'gobanking' database exists
& (Join-Path $root 'run-db.ps1')

if (-not $env:APP_ENV)              { $env:APP_ENV = 'development' }
if (-not $env:HTTP_PORT)            { $env:HTTP_PORT = '8080' }
if (-not $env:DATABASE_URL)         { $env:DATABASE_URL = 'postgres://postgres:admin@localhost:5432/gobanking?sslmode=disable' }
if (-not $env:JWT_SECRET)           { $env:JWT_SECRET = 'dev-only-gobanking-jwt-secret-key-min-32-bytes' }
if (-not $env:CORS_ALLOWED_ORIGINS) { $env:CORS_ALLOWED_ORIGINS = 'http://localhost:5173,http://127.0.0.1:5173,http://localhost:3000' }
if (-not $env:AUTO_MIGRATE)         { $env:AUTO_MIGRATE = 'true' }
if (-not $env:AUTO_SEED)            { $env:AUTO_SEED = 'true' }

Set-Location (Join-Path $root 'backend')
New-Item -ItemType Directory -Force -Path $devDir | Out-Null
$binPath = Join-Path $devDir 'gobanking-api.exe'

Write-Host "Compiling latest Go source code (./cmd/api) ..."
go build -o $binPath ./cmd/api
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

Write-Host "Starting GoBanking Gin API on http://localhost:$($env:HTTP_PORT) (DB: localhost:5432/gobanking) ..."
Write-Host "Swagger UI: http://localhost:$($env:HTTP_PORT)/swagger/index.html"
& $binPath
