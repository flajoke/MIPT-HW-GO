$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot

if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    throw 'Go не найден. Установите Go 1.22 или новее и откройте PowerShell заново.'
}
if (-not (Get-Command docker -ErrorAction SilentlyContinue)) {
    throw 'Docker не найден. Установите Docker Desktop, запустите его и повторите команду.'
}
docker info --format '{{.ServerVersion}}'
if ($LASTEXITCODE -ne 0) { throw 'Docker недоступен. Запустите Docker Desktop и дождитесь готовности.' }

docker compose up -d --wait db redis
if ($LASTEXITCODE -ne 0) { throw 'Не удалось запустить PostgreSQL и Redis. Проверьте логи db/redis и доступность порта 15432.' }

if (-not $env:DATABASE_URL) { $env:DATABASE_URL = 'postgres://postgres:postgres@localhost:15432/cashapp?sslmode=disable' }
if (-not $env:REQUEST_TIMEOUT) { $env:REQUEST_TIMEOUT = '2s' }
if (-not $env:REPORT_WORK_DELAY) { $env:REPORT_WORK_DELAY = '0s' }
if (-not $env:BULK_WORK_DELAY) { $env:BULK_WORK_DELAY = '0s' }

$goose = Get-Command goose -ErrorAction SilentlyContinue
if ($goose) {
    $goosePath = $goose.Source
} else {
    $goBin = go env GOBIN
    if (-not $goBin) {
        $goPath = (go env GOPATH).Split([System.IO.Path]::PathSeparator)[0]
        $goBin = Join-Path $goPath 'bin'
    }
    $goosePath = Join-Path $goBin 'goose.exe'
    if (-not (Test-Path $goosePath)) {
        go install -tags 'no_clickhouse no_libsql no_mssql no_mysql no_sqlite3 no_vertica no_ydb' github.com/pressly/goose/v3/cmd/goose@v3.22.1
        if ($LASTEXITCODE -ne 0) { throw 'Не удалось установить Goose.' }
    }
}
& $goosePath -dir .\ledger\migrations postgres $env:DATABASE_URL up
if ($LASTEXITCODE -ne 0) { throw 'Миграции завершились с ошибкой.' }

docker compose up -d --build --wait gateway
if ($LASTEXITCODE -ne 0) { throw 'Gateway не запустился. Проверьте docker compose logs gateway.' }
docker compose ps
Write-Host 'Gateway: http://localhost:8080/ping'
