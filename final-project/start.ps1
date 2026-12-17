$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
if (-not (Get-Command docker -ErrorAction SilentlyContinue)) { throw 'Install and start Docker Desktop (Linux containers).' }
& docker info *> $null
if ($LASTEXITCODE -ne 0) { throw 'Start Docker Desktop and wait until it is ready.' }
if (-not (Test-Path '.env')) {
    function New-Hex([int] $length) {
        $bytes = New-Object byte[] $length
        $rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
        try { $rng.GetBytes($bytes) } finally { $rng.Dispose() }
        return ([BitConverter]::ToString($bytes)).Replace('-', '').ToLowerInvariant()
    }
    $text = [IO.File]::ReadAllText((Join-Path $PSScriptRoot '.env.example'))
    $text = $text -replace '(?m)^POSTGRES_PASSWORD=.*$', ('POSTGRES_PASSWORD=' + (New-Hex 24))
    $text = $text -replace '(?m)^JWT_SECRET=.*$', ('JWT_SECRET=' + (New-Hex 32))
    [IO.File]::WriteAllText((Join-Path $PSScriptRoot '.env'), $text, (New-Object System.Text.UTF8Encoding($false)))
    Write-Host 'Created .env with random secrets.'
}
& docker compose config --quiet
if ($LASTEXITCODE -ne 0) { throw 'Invalid Compose configuration.' }
& docker compose build
if ($LASTEXITCODE -ne 0) { throw 'Build failed.' }
try {
    & docker compose up -d redis
    if ($LASTEXITCODE -ne 0) { Write-Warning 'Redis is unavailable. Reports will use PostgreSQL.' }
} catch {
    Write-Warning 'Redis is unavailable. Reports will use PostgreSQL.'
}
& docker compose up --no-build -d --wait --wait-timeout 240 gateway
if ($LASTEXITCODE -ne 0) { throw 'Startup failed. Run: docker compose logs --tail=100' }
& docker compose ps
Write-Host 'Ready. Next: powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\demo.ps1'
