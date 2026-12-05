$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
if (-not (Test-Path .env)) {
    Copy-Item .env.example .env
    Write-Host 'Создан .env с локальными учебными настройками.'
}
docker info --format '{{.ServerVersion}}'
if ($LASTEXITCODE -ne 0) { throw 'Запустите Docker Desktop и дождитесь готовности.' }
docker compose config --quiet
if ($LASTEXITCODE -ne 0) { throw 'Проверьте .env и docker-compose.yml.' }
$configText = docker compose config --format json
if ($LASTEXITCODE -ne 0) { throw 'Не удалось прочитать конфигурацию Compose.' }
$config = ($configText -join "`n") | ConvertFrom-Json
$databaseHost = ([Uri]$config.services.ledger.environment.DATABASE_URL).DnsSafeHost
if ($databaseHost -eq 'localhost' -or $databaseHost -eq '127.0.0.1') {
    throw 'DATABASE_URL указывает на localhost внутри контейнера. Для Compose нужен db:5432. Если осталась переменная прошлой лабы: Remove-Item Env:DATABASE_URL, затем проверьте .env.'
}
docker compose up -d --wait db
if ($LASTEXITCODE -ne 0) { throw 'PostgreSQL не запустился. Проверьте порт 15432 и логи db.' }
docker compose run --build --rm migrate up
if ($LASTEXITCODE -ne 0) { throw 'Миграции не применились; приложения не запускаются.' }
docker compose up -d --build --wait ledger gateway
if ($LASTEXITCODE -ne 0) { throw 'Проверьте docker compose logs ledger gateway.' }
docker compose ps
Write-Host 'Готово. Следующий шаг: powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\check.ps1'
