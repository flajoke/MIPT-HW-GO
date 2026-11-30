# Домашнее задание 11 — Docker и Compose

Gateway запускается в контейнере вместе с PostgreSQL и Redis. Ledger остаётся библиотекой внутри Gateway. Для Ledger подготовлен отдельный multi-stage Dockerfile, но сервиса ledger в Compose нет.

## Что понадобится

- Запущенный Docker Desktop с Linux containers, Docker Compose 2.17+ и BuildKit/buildx.
- Go 1.22+ и Goose на компьютере для явного шага миграций. Сам Gateway собирается в Docker с Go 1.26.
- Свободные порты 8080 и 15432, интернет для первой загрузки образов и модулей.

Корень проекта этой лабы — папка homework-11. Все команды ниже выполняются из неё, кроме явно указанных.

Остановите старый Gateway через Ctrl+C. Контейнеры ДЗ 10 остановите из корня MIPT_HW_GO:

```powershell
docker compose -f .\homework-10\compose.yaml down
cd .\homework-11
```

Данные прежних лаб остаются в их volumes. ДЗ 11 использует отдельный volume. В этой папке один Compose-файл — docker-compose.yml.

## Последовательность запуска

### 1. Запустить БД и Redis, дождаться healthcheck

```powershell
docker compose up -d --wait db redis
docker compose ps
```

У db и redis должен быть статус healthy. Параметр --wait ожидает готовности. Создаются база cashapp и пользователь postgres с паролем postgres. Эти реквизиты предназначены для локальной учебной среды.

### 2. Применить миграции Goose с компьютера

```powershell
$env:DATABASE_URL = 'postgres://postgres:postgres@localhost:15432/cashapp?sslmode=disable'
go install -tags 'no_clickhouse no_libsql no_mssql no_mysql no_sqlite3 no_vertica no_ydb' github.com/pressly/goose/v3/cmd/goose@v3.22.1
$goose = Join-Path (go env GOPATH) 'bin\goose.exe'
& $goose -dir .\ledger\migrations postgres $env:DATABASE_URL up
& $goose -dir .\ledger\migrations postgres $env:DATABASE_URL status
```

При заданном GOBIN используйте goose.exe из этой папки. Если Goose уже установлен и находится в PATH, достаточно `goose -dir .\ledger\migrations postgres $env:DATABASE_URL up`.

Goose запускается на компьютере и подключается к localhost:15432 через опубликованный порт. Gateway находится в Compose-сети и подключается к **db:5432**. Внутри контейнера localhost означал бы сам контейнер Gateway, а не PostgreSQL.

Миграции выполняются до запуска Gateway, отдельно от фабрики Ledger. Сервиса миграций в Compose нет. Для отката последней миграции:

```powershell
& $goose -dir .\ledger\migrations postgres $env:DATABASE_URL down
```

Откат удаляет соответствующую таблицу и данные. После отката перед запуском Gateway выполните up.

### 3. Собрать и запустить Gateway

```powershell
$env:REQUEST_TIMEOUT = '2s'
$env:REPORT_WORK_DELAY = '0s'
$env:BULK_WORK_DELAY = '0s'
docker compose build gateway
docker compose up -d --wait gateway
docker compose ps
```

В стенде работают ровно три сервиса: db, redis и gateway. Ledger отдельно не запускается. Gateway зависит от healthy-состояния db и redis. Его healthcheck каждые 5 секунд выполняет внутри контейнера `wget -qO- http://localhost:8080/ping`.

Проверьте логи:

```powershell
docker compose logs --tail 50 gateway
```

Ожидаются сообщения о подключении Ledger к PostgreSQL и Redis и строка Gateway listening on http://localhost:8080. В docker compose ps состояние gateway должно стать healthy. Если миграции пропущены, Gateway завершится с сообщением о недоступной схеме: примените Goose up и повторите запуск.

### Вспомогательный запуск PowerShell

Вместо ручных шагов можно выполнить:

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\start.ps1
```

Скрипт повторяет тот же порядок: db/redis → Goose на компьютере → сборка/запуск Gateway → список контейнеров. Он не запускает go run. После завершения скрипта контейнеры продолжают работать в фоне, терминал можно закрыть.

## Проверка /ping снаружи и внутри контейнера

```powershell
Invoke-RestMethod -Uri http://localhost:8080/ping
docker compose exec -T gateway wget -qO- http://localhost:8080/ping
```

В обоих случаях ожидается ровно `pong`. GET /ping возвращает 200 и text/plain; charset=utf-8. Это лёгкая проверка жизни процесса без SQL-запросов. API-маршруты по-прежнему возвращают JSON.

Для проверки статуса через cURL в Windows используйте curl.exe, чтобы не вызвать одноимённый псевдоним PowerShell:

```powershell
curl.exe -i http://localhost:8080/ping
```

## Быстрая проверка всех API

После готовности контейнеров:

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\check.ps1
```

Скрипт проверяет /ping снаружи и внутри Gateway, POST/GET бюджетов, POST/GET транзакций, отчёт и bulk. Он создаёт уникальную тестовую категорию, поэтому его можно повторять без конфликта с прежним бюджетом. Успех отмечается строкой OK. Добавленные тестовые расходы сохраняются в PostgreSQL.

### Ручные PowerShell-запросы

На пустой БД:

```powershell
Invoke-RestMethod -Method Post -Uri http://localhost:8080/api/budgets -ContentType 'application/json' -Body '{"category":"food","limit":500}'
Invoke-RestMethod -Method Post -Uri http://localhost:8080/api/transactions -ContentType 'application/json' -Body '{"amount":450,"category":"food","description":"lunch","date":"2026-11-29"}'
Invoke-RestMethod -Uri http://localhost:8080/api/budgets
Invoke-RestMethod -Uri http://localhost:8080/api/transactions
Invoke-RestMethod -Uri 'http://localhost:8080/api/reports/summary?from=2026-11-01&to=2026-11-30' | ConvertTo-Json -Depth 5
```

Ожидаются 201 при создании, 200 при чтении; отчёт содержит сумму food=450. Для bulk:

```powershell
$body = '[{"amount":10,"category":"food","date":"2026-11-29"},{"amount":0,"category":"food","date":"2026-11-29"}]'
Invoke-RestMethod -Method Post -Uri 'http://localhost:8080/api/transactions/bulk?workers=2' -ContentType 'application/json' -Body $body | ConvertTo-Json -Depth 5
```

Ожидается 200 со сводкой accepted=1, rejected=1, unprocessed=0 и ошибкой элемента с index=1. При повторении ручных POST будут создаваться новые расходы, поэтому может сработать лимит.

### cURL (Bash)

```sh
curl -i http://localhost:8080/ping
curl -i -X POST http://localhost:8080/api/budgets -H 'Content-Type: application/json' -d '{"category":"food","limit":500}'
curl -i http://localhost:8080/api/budgets
curl -i -X POST http://localhost:8080/api/transactions -H 'Content-Type: application/json' -d '{"amount":450,"category":"food","description":"lunch","date":"2026-11-29"}'
curl -i http://localhost:8080/api/transactions
curl -i 'http://localhost:8080/api/reports/summary?from=2026-11-01&to=2026-11-30'
curl -i -X POST 'http://localhost:8080/api/transactions/bulk?workers=2' -H 'Content-Type: application/json' -d '[{"amount":10,"category":"food","date":"2026-11-29"},{"amount":0,"category":"food","date":"2026-11-29"}]'
```

## Отдельные docker build / docker run

### Образ Gateway

Из homework-11:

```powershell
docker build --build-context ledger=./ledger -f .\gateway\Dockerfile -t cashapp-gateway:hw11 .\gateway
```

Основной build context — ./gateway. Дополнительный именованный контекст ledger передаёт ./ledger в builder. Это сохраняет локальный replace => ../ledger без копирования Ledger в каталог Gateway. В Compose этот параметр уже задан через build.additional_contexts. Docker Desktop должен поддерживать BuildKit/buildx; Compose — версию 2.17 или новее.

При уже запущенных db/redis и применённых миграциях остановите Compose-контейнер Gateway, чтобы освободить 8080:

```powershell
docker compose stop gateway
docker run --rm --name cashapp-hw11-manual --network homework-11_default -p 127.0.0.1:8080:8080 -e 'DATABASE_URL=postgres://postgres:postgres@db:5432/cashapp?sslmode=disable' -e 'REDIS_ADDR=redis:6379' -e 'REQUEST_TIMEOUT=2s' cashapp-gateway:hw11
```

Проверьте /ping во втором окне. Ctrl+C останавливает ручной контейнер; затем `docker compose up -d --wait gateway` вернёт запуск через Compose.

### Образ Ledger

```powershell
docker build -f .\ledger\Dockerfile -t cashapp-ledger:hw11 .\ledger
```

Ledger сейчас библиотека и не имеет отдельного сервера. Поэтому образ содержит существующий исполняемый cmd/check: он проверяет PostgreSQL, Redis и схему, закрывает подключения и завершается. При необходимости его можно проверить в сети стенда:

```powershell
docker run --rm --network homework-11_default -e 'DATABASE_URL=postgres://postgres:postgres@db:5432/cashapp?sslmode=disable' -e 'REDIS_ADDR=redis:6379' cashapp-ledger:hw11
```

Сервиса ledger в docker-compose.yml нет. Отдельный сетевой сервис Ledger будет добавлен в следующем задании.

## Устройство образов и стенда

Оба Dockerfile используют два этапа: builder на golang:1.26-alpine, runner на alpine:3.24. Сначала копируются go.mod/go.sum и выполняется go mod download; затем исходники и CGO_ENABLED=0 go build с -trimpath и -ldflags="-s -w". В runner попадает только бинарник, без Go и исходников; запуск — от непривилегированного пользователя app. CA-сертификаты доступны, wget входит в Alpine и используется healthcheck Gateway.

PostgreSQL использует postgres:19-alpine. Volume подключён к /var/lib/postgresql согласно расположению данных в официальных образах PostgreSQL 18+. Схема budgets/expenses и SQL-логика не менялись. Redis нужен, потому что сервис отчётов из предыдущих лаб использует его при старте; он доступен только внутри Compose-сети.

| Сервис | Адрес внутри сети | Адрес с компьютера |
|---|---|---|
| db | db:5432 | localhost:15432 |
| redis | redis:6379 | Не опубликован |
| gateway | gateway:8080 | localhost:8080 |

В environment Gateway явно заданы DATABASE_URL на db:5432, REDIS_ADDR=redis:6379, REDIS_DB=0, пустой REDIS_PASSWORD. REQUEST_TIMEOUT по умолчанию 2s, REPORT_WORK_DELAY и BULK_WORK_DELAY — 0s; их можно задать в окружении перед запуском. После изменения переменных пересоздайте Gateway: `docker compose up -d --force-recreate --wait gateway`.

Уже реализованные лимиты бюджета, 504 с частичной сводкой bulk, конкурентный отчёт, heartbeat и кеш Redis сохранены.

## Проверка сохранности и остановка

```powershell
docker compose restart gateway
Invoke-RestMethod -Uri http://localhost:8080/api/transactions
```

Дождитесь healthy после перезапуска. Данные должны остаться в PostgreSQL.

```powershell
docker compose down
```

Обычный down сохраняет volume. `docker compose down -v` удалит данные и для повседневной остановки не нужен.

## Тесты

Unit-тесты и HTTP-тесты из предыдущих лаб, включая новый /ping:

```powershell
cd .\ledger
go test ./... -race
go vet ./...
cd ..\gateway
go test ./... -race
go vet ./...
```

На Windows -race требует настроенного C-компилятора. Обычные тесты: `go test ./...`. Проверка синтаксиса и связей Compose из homework-11: `docker compose config --quiet`. Полная проверка контейнеров: сборка обоих образов, запуск по шагам выше, check.ps1 и docker compose ps с healthy для всех трёх сервисов.

## Справка

- [Docker: additional build contexts](https://docs.docker.com/reference/compose-file/build/#additional_contexts)
- [Официальный образ PostgreSQL: теги и расположение данных](https://hub.docker.com/_/postgres)
