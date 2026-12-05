$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
$configText = docker compose config --format json
if ($LASTEXITCODE -ne 0) { throw 'Не удалось прочитать конфигурацию Compose.' }
$config = ($configText -join "`n") | ConvertFrom-Json
$port = $config.services.gateway.ports[0].published
$httpPort = $config.services.gateway.environment.HTTP_PORT
$base = "http://localhost:$port"
$ready = Invoke-RestMethod -Uri "$base/ready"
if ($ready.status -ne 'ready') { throw 'Gateway или Ledger не готовы.' }

$ping = Invoke-RestMethod -Uri "$base/ping"
if ($ping -ne 'pong') { throw 'GET /ping не вернул pong.' }

$category = 'check12-' + [Guid]::NewGuid().ToString('N')
$budgetBody = @{ category = $category; limit = 500 } | ConvertTo-Json -Compress
$budget = Invoke-RestMethod -Method Post -Uri "$base/api/budgets" -ContentType 'application/json' -Body $budgetBody
if ($budget.category -ne $category -or $budget.limit -ne 500) { throw 'Некорректный ответ создания бюджета.' }

$txBody = @{ amount = 450; category = $category; description = 'container check'; date = '2026-12-05' } | ConvertTo-Json -Compress
$tx = Invoke-RestMethod -Method Post -Uri "$base/api/transactions" -ContentType 'application/json' -Body $txBody
if ($tx.amount -ne 450 -or $tx.id -lt 1) { throw 'Некорректный ответ создания транзакции.' }

$budgets = @(Invoke-RestMethod -Uri "$base/api/budgets")
if (-not ($budgets | Where-Object { $_.category -eq $category -and $_.limit -eq 500 })) { throw 'GET не вернул бюджет.' }
function Assert-ApiError([string]$path, [string]$body, [int]$expected) {
    $caught = $null
    try { Invoke-RestMethod -Method Post -Uri "$base$path" -ContentType 'application/json' -Body $body | Out-Null } catch { $caught = $_ }
    if (-not $caught -or -not $caught.Exception.Response) { throw "Ожидался HTTP $expected для $path." }
    if ([int]$caught.Exception.Response.StatusCode -ne $expected) { throw "Неверный HTTP-код для $path`: $($caught.Exception.Response.StatusCode)." }
    $text = $caught.ErrorDetails.Message
    if (-not $text) {
        $reader = New-Object System.IO.StreamReader($caught.Exception.Response.GetResponseStream())
        try { $text = $reader.ReadToEnd() } finally { $reader.Dispose() }
    }
    $errorBody = $text | ConvertFrom-Json
    if (-not $errorBody.error) { throw 'Ошибка API должна содержать поле error.' }
}
$exceededBody = @{ amount = 100; category = $category; date = '2026-12-05' } | ConvertTo-Json -Compress
Assert-ApiError '/api/transactions' $exceededBody 409
Assert-ApiError '/api/transactions' '{"amount":1,"category":"invalid","date":"bad"}' 400

$transactions = @(Invoke-RestMethod -Uri "$base/api/transactions")
if (-not ($transactions | Where-Object { $_.id -eq $tx.id -and $_.category -eq $category })) { throw 'GET не вернул транзакцию.' }

$report = Invoke-RestMethod -Uri "$base/api/reports/summary?from=2026-12-01&to=2026-12-31"
if (-not ($report.categories | Where-Object { $_.category -eq $category -and $_.amount -eq 450 })) { throw 'Неверная сумма категории в отчёте.' }

$bulkBody = @(
    @{ amount = 10; category = $category; date = '2026-12-05' },
    @{ amount = 0; category = $category; date = '2026-12-05' }
) | ConvertTo-Json -Compress
$bulk = Invoke-RestMethod -Method Post -Uri "$base/api/transactions/bulk?workers=2" -ContentType 'application/json' -Body $bulkBody
if ($bulk.accepted -ne 1 -or $bulk.rejected -ne 1 -or $bulk.unprocessed -ne 0) { throw 'Некорректная сводка пакетного импорта.' }

$inside = docker compose exec -T gateway wget -qO- "http://127.0.0.1:$httpPort/ping"
if ($LASTEXITCODE -ne 0 -or $inside -ne 'pong') { throw 'Проверка /ping внутри контейнера не прошла.' }

docker compose exec -T ledger /app/ledger health
if ($LASTEXITCODE -ne 0) { throw 'Ledger gRPC Health Check не прошёл.' }

Write-Host 'OK: 400/409; /ready; gRPC; /ping снаружи и внутри контейнера; бюджеты; транзакции; отчёт; bulk.'
Write-Host "Создана тестовая категория: $category"
$bulk | ConvertTo-Json -Depth 5
