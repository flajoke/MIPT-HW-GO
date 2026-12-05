$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
$base = 'http://localhost:8080'

$ping = Invoke-RestMethod -Uri "$base/ping"
if ($ping -ne 'pong') { throw 'GET /ping не вернул pong.' }

$category = 'check11-' + [Guid]::NewGuid().ToString('N')
$budgetBody = @{ category = $category; limit = 500 } | ConvertTo-Json -Compress
$budget = Invoke-RestMethod -Method Post -Uri "$base/api/budgets" -ContentType 'application/json' -Body $budgetBody
if ($budget.category -ne $category -or $budget.limit -ne 500) { throw 'Некорректный ответ создания бюджета.' }

$txBody = @{ amount = 450; category = $category; description = 'container check'; date = '2026-11-29' } | ConvertTo-Json -Compress
$tx = Invoke-RestMethod -Method Post -Uri "$base/api/transactions" -ContentType 'application/json' -Body $txBody
if ($tx.amount -ne 450 -or $tx.id -lt 1) { throw 'Некорректный ответ создания транзакции.' }

$budgets = @(Invoke-RestMethod -Uri "$base/api/budgets")
if (-not ($budgets | Where-Object { $_.category -eq $category -and $_.limit -eq 500 })) { throw 'GET не вернул бюджет.' }
$transactions = @(Invoke-RestMethod -Uri "$base/api/transactions")
if (-not ($transactions | Where-Object { $_.id -eq $tx.id -and $_.category -eq $category })) { throw 'GET не вернул транзакцию.' }

$report = Invoke-RestMethod -Uri "$base/api/reports/summary?from=2026-11-01&to=2026-11-30"
if (-not ($report.categories | Where-Object { $_.category -eq $category -and $_.amount -eq 450 })) { throw 'Неверная сумма категории в отчёте.' }

$bulkBody = @(
    @{ amount = 10; category = $category; date = '2026-11-29' },
    @{ amount = 0; category = $category; date = '2026-11-29' }
) | ConvertTo-Json -Compress
$bulk = Invoke-RestMethod -Method Post -Uri "$base/api/transactions/bulk?workers=2" -ContentType 'application/json' -Body $bulkBody
if ($bulk.accepted -ne 1 -or $bulk.rejected -ne 1 -or $bulk.unprocessed -ne 0) { throw 'Некорректная сводка пакетного импорта.' }

$inside = docker compose exec -T gateway wget -qO- http://localhost:8080/ping
if ($LASTEXITCODE -ne 0 -or $inside -ne 'pong') { throw 'Проверка /ping внутри контейнера не прошла.' }

Write-Host 'OK: /ping снаружи и внутри контейнера; бюджеты; транзакции; отчёт; bulk.'
Write-Host "Создана тестовая категория: $category"
$bulk | ConvertTo-Json -Depth 5
