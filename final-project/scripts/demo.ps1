param([string]$BaseUrl = 'http://localhost:8080')
$ErrorActionPreference = 'Stop'
$BaseUrl = $BaseUrl.TrimEnd('/')
$identity = [Guid]::NewGuid().ToString('N').Substring(0,12)
$credentials = @{ email = "demo-$identity@example.test"; password = "Demo-$identity-2026" } | ConvertTo-Json
function PostJson($path, $body, $headers = @{}) {
    $json = $body | ConvertTo-Json -Depth 10 -Compress
    Invoke-RestMethod -Method Post -Uri "$BaseUrl$path" -ContentType 'application/json; charset=utf-8' -Headers $headers -Body ([Text.Encoding]::UTF8.GetBytes($json))
}
Invoke-RestMethod "$BaseUrl/ping"
Invoke-RestMethod "$BaseUrl/ready"
Invoke-RestMethod -Method Post -Uri "$BaseUrl/api/auth/register" -ContentType 'application/json' -Body $credentials | Out-Null
$login = Invoke-RestMethod -Method Post -Uri "$BaseUrl/api/auth/login" -ContentType 'application/json' -Body $credentials
$headers = @{ Authorization = "Bearer $($login.access_token)" }
PostJson '/api/budgets' @{ category='food'; limit=1000 } $headers
PostJson '/api/transactions' @{ amount=125.50; category='food'; description='Lunch'; date='2026-12-13' } $headers
try {
    PostJson '/api/transactions' @{ amount=1000; category='food'; description='Over budget'; date='2026-12-13' } $headers
    throw 'ERROR: budget limit was not enforced.'
} catch {
    if ($_.Exception.Response -and [int]$_.Exception.Response.StatusCode -eq 409) { Write-Host 'PASS: over-budget request returned 409.' } else { throw }
}
$path = '/api/reports/summary?from=2026-12-01&to=2026-12-31'
$report = Invoke-RestMethod "$BaseUrl$path" -Headers $headers
$report | ConvertTo-Json -Depth 10
if ($report.total -ne 125.50) { throw 'Unexpected report total.' }
Invoke-RestMethod "$BaseUrl$path" -Headers $headers | Out-Null
Invoke-RestMethod "$BaseUrl/api/budgets" -Headers $headers | Out-Null
Invoke-RestMethod "$BaseUrl/api/budgets" -Headers $headers | Out-Null
$csv = "amount,category,description,date`n10.25,food,Imported,2026-12-13`n0,food,Invalid,2026-12-13`n"
$imported = Invoke-RestMethod -Method Post -Uri "$BaseUrl/api/transactions/import.csv" -Headers $headers -ContentType 'text/csv; charset=utf-8' -Body ([Text.Encoding]::UTF8.GetBytes($csv))
if ($imported.accepted -ne 1 -or $imported.rejected -ne 1) { throw 'Unexpected CSV result.' }
$imported | ConvertTo-Json -Depth 10
$export = Invoke-WebRequest -UseBasicParsing "$BaseUrl/api/transactions/export.csv" -Headers $headers
if ($export.StatusCode -ne 200 -or $export.Content -notmatch 'amount,category,description,date') { throw 'Unexpected CSV export.' }
Write-Host 'PASS: CSV export.'
Write-Host 'ALL CHECKS PASSED.'
