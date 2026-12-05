# Домашнее задание 12 — отдельный Ledger по gRPC

Gateway принимает HTTP и обращается к отдельному процессу Ledger по gRPC. Только Ledger знает про PostgreSQL, Redis, домен и репозитории. Прежние HTTP-контракты, лимиты бюджета, конкурентный отчёт и worker-pool импорта сохранены.

## Структура

```text
homework-12/
  proto/ledger/v1/ledger.proto
  gateway/
    main.go
    internal/api/           # HTTP, DTO, middleware, /ping, /ready
    internal/ledgerclient/  # gRPC-клиент и преобразование сообщений
    ledger/v1/             # локальный сгенерированный protobuf/gRPC
    Dockerfile
  ledger/
    cmd/ledger/            # gRPC-сервер, сигналы, health-команда
    internal/grpcapi/      # адаптер сервиса и gRPC Health
    internal/domain/
    internal/service/
    internal/repository/pg/
    internal/app/
    ledger/v1/             # локальный сгенерированный protobuf/gRPC
    migrations/
    Dockerfile
  tools/goose.Dockerfile
  docker-compose.yml
  .env.example
  Makefile
  start.ps1
  check.ps1
```

В gateway/go.mod больше нет require/replace на Ledger, pgx или Redis. Оба сервиса собираются независимо с контекстами ./gateway и ./ledger. Сгенерированные файлы включены: для обычного запуска protoc и Go на компьютере не нужны.

## Быстрый запуск в Windows / PowerShell

Нужны запущенный Docker Desktop с Linux containers и Compose v2. Остановите Gateway предыдущей лабы, если он запущен через go run. Из корня MIPT_HW_GO остановите контейнеры ДЗ 11 и перейдите в новую папку:

```powershell
docker compose -f .\homework-11\docker-compose.yml down
cd .\homework-12
Copy-Item .env.example .env
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\start.ps1
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\check.ps1
```

Если .env уже настроен, не перезаписывайте его. start.ps1 создаёт его только при отсутствии. Скрипт запускает db, ждёт healthy, применяет Goose через отдельный временный контейнер, затем собирает и запускает ledger/gateway и ждёт готовности. Миграции не запускаются внутри приложений. Redis поднимается как зависимость Ledger. После завершения скрипта приложения работают в фоне.

Ожидаются четыре работающих контейнера: **db, redis, ledger, gateway**, все healthy. Контейнер migrate выполняется одноразово и удаляется. check.ps1 создаёт уникальную категорию, проверяет HTTP через gRPC, /ready, /ping снаружи и внутри Gateway, бюджеты, транзакции, отчёт и bulk. Успех — строка OK. Тестовые расходы остаются в БД.

Переменные текущего PowerShell имеют приоритет над .env. Если сохранились настройки прошлых лабораторных, очистите их перед запуском:

```powershell
Remove-Item Env:DATABASE_URL, Env:LEDGER_ADDR, Env:REDIS_ADDR, Env:REQUEST_TIMEOUT, Env:REPORT_WORK_DELAY, Env:BULK_WORK_DELAY -ErrorAction SilentlyContinue
```

Внутри контейнеров DATABASE_URL должен указывать на **db:5432**, LEDGER_ADDR — **ledger:50051**, REDIS_ADDR — **redis:6379**. localhost внутри контейнера означает этот же контейнер. Порт PostgreSQL с компьютера остаётся 15432.

## Makefile (Linux, macOS, WSL / Git Bash с GNU Make)

Из homework-12, при запущенном Docker:

```sh
cp .env.example .env
# При необходимости отредактировать .env.
make migrate-up
make compose-up
curl http://localhost:8080/ping
curl http://localhost:8080/ready
curl http://localhost:8080/api/transactions
```

make migrate-up сам запускает Compose-БД и дожидается готовности. DATABASE_URL читается из .env и передаётся Goose внутри Compose-сети, поэтому здесь используется db:5432. На компьютере Goose устанавливать не требуется. make compose-up повторяет безопасный goose up, затем запускает приложения: после подготовки .env всю установку стенда можно выполнить **одной командой make compose-up**.

| Цель | Действие |
|---|---|
| make build | Статические бинарники bin/ledger и bin/gateway; нужен Go 1.24+ |
| make test | go test ./... в обоих модулях |
| make race | go test -race ./... в обоих модулях; нужен C-компилятор |
| make vet | go vet ./... в обоих модулях |
| make tools | Установить два Go-плагина protoc фиксированных версий |
| make proto | Перегенерировать код в обоих модулях |
| make migrate-up | Запустить db, дождаться healthy, применить Goose up |
| make migrate-down | Откатить последнюю миграцию; соответствующая таблица и данные удаляются |
| make compose-up | Миграции, сборка, запуск и ожидание готовности стенда |
| make compose-down | Остановить и удалить контейнеры, сохранив volume PostgreSQL |
| make logs | Поток логов gateway, ledger и db |
| make config | Проверить конфигурацию Compose |

ENV_FILE можно переопределить: `make compose-up ENV_FILE=.env.local`. Переменные процесса имеют приоритет над файлом. Build/test/proto не подключаются к БД и не требуют секретов из .env. Для Go и protoc доступны переопределения GO и PROTOC.

## Проверка Compose и отдельный запуск по шагам

```sh
docker compose config --quiet
docker compose up -d --wait db redis
docker compose run --build --rm migrate up
docker compose up -d --build --wait ledger
docker compose up -d --build --wait gateway
docker compose ps
docker compose logs --tail 50 ledger gateway
```

Лог Ledger содержит `Ledger gRPC listening on ...:50051`, а Gateway — `connected to Ledger at ledger:50051`. При HTTP-запросах Ledger логирует полное имя gRPC-метода, статус и длительность. Это позволяет увидеть, что запрос дошёл до отдельного процесса.

Сборка образов вручную:

```sh
docker build -t cashapp-ledger:hw12 ./ledger
docker build -t cashapp-gateway:hw12 ./gateway
```

## Переменные окружения

Все настройки запуска вынесены в .env.example. .env исключён из Git.

| Переменная | По умолчанию / назначение |
|---|---|
| COMPOSE_PROJECT_NAME | homework-12; отдельные сеть и volume этой лабы |
| DATABASE_URL | postgres://postgres:postgres@db:5432/cashapp?sslmode=disable; Ledger и Goose внутри Compose |
| LOCAL_DATABASE_URL | Такой же адрес с localhost:15432 для необязательного нативного запуска Ledger |
| POSTGRES_USER / POSTGRES_PASSWORD / POSTGRES_DB | postgres / postgres / cashapp; должны соответствовать DATABASE_URL |
| POSTGRES_IMAGE | postgres:19-alpine; volume /var/lib/postgresql соответствует образам 18+ |
| DB_BIND_ADDR / DB_PUBLISHED_PORT | 127.0.0.1 / 15432; публикация БД только на loopback |
| GRPC_HOST / GRPC_PORT | 0.0.0.0 / 50051; слушатель Ledger |
| LEDGER_ADDR | ledger:50051 в Compose; localhost:50051 при нативном запуске Gateway |
| HTTP_HOST / HTTP_PORT | 0.0.0.0 / 8080; слушатель Gateway внутри контейнера |
| GATEWAY_BIND_ADDR / GATEWAY_PUBLISHED_PORT | 127.0.0.1 / 8080; адрес и порт с компьютера |
| REDIS_IMAGE / REDIS_ADDR | redis:7-alpine / redis:6379 |
| REDIS_DB / REDIS_PASSWORD | 0 / пусто; пароль применяется и Redis, и Ledger |
| REQUEST_TIMEOUT | 2s; HTTP context → gRPC deadline → SQL/Redis context |
| READY_TIMEOUT | 1s; ограничение проверки готовности |
| STARTUP_TIMEOUT | 10s; подключение при старте |
| SHUTDOWN_TIMEOUT | 5s; ожидание активных запросов при завершении |
| STOP_GRACE_PERIOD | 10s; ожидание Docker до принудительной остановки, задавайте больше SHUTDOWN_TIMEOUT |
| REPORT_WORK_DELAY / BULK_WORK_DELAY | 0s / 0s; отменяемые задержки только для демонстрации таймаутов |

Ledger сохраняет fallback DB_HOST, DB_PORT, DB_USER, DB_PASS, DB_NAME, если DATABASE_URL не задан. В Compose основной способ — DATABASE_URL. Gateway не получает реквизиты БД или Redis.

## /ping, /ready и завершение

- GET /ping → 200, text/plain, ровно pong. Проверка HTTP-процесса без обращения в Ledger.
- GET /ready → 200, JSON {"status":"ready"}, если gRPC Health Ledger сообщает готовность и PostgreSQL/Redis доступны.
- При недоступном Ledger, БД, Redis или остановке → /ready возвращает 503, {"error":"not ready"}.
- Healthcheck Gateway использует /ready. Ledger проверяется командой `/app/ledger health` через стандартный gRPC Health Check, включающий реальные PingContext/Ping хранилищ.
- SIGINT/SIGTERM переводят сервис в состояние остановки. Gateway вызывает http.Server.Shutdown, затем закрывает gRPC-соединение. Ledger вызывает GracefulStop, ограничивает ожидание SHUTDOWN_TIMEOUT и затем закрывает PostgreSQL/Redis. Compose останавливает Gateway раньше Ledger и БД по зависимостям.

Проверка сохранности:

```sh
docker compose restart ledger gateway
# Дождаться healthy в docker compose ps, затем:
curl http://localhost:8080/api/transactions
```

Для проверки /ready при сбое: `docker compose stop ledger`; /ping останется 200, /ready станет 503, обычные API вернут 500 по правилу отображения Unavailable. Затем `docker compose up -d --wait ledger gateway` восстановит стенд.

## gRPC-контракт и генерация

Источник — proto/ledger/v1/ledger.proto. Пять unary RPC: AddTransaction, ListTransactions, SetBudget, ListBudgets, GetReportSummary. Отчёт передаёт totals как map<string,double>, а Gateway преобразует её в прежний HTTP-ответ from/to/total/categories с сортировкой категорий.

Дополнительный ImportTransactions — server-streaming RPC для /api/transactions/bulk. Пул воркеров остаётся внутри Ledger. Коллектор отправляет снимки прогресса и финальную сводку. Gateway возвращает клиенту один обычный JSON, а не поток HTTP. Так отмена gRPC не уничтожает уже полученные подтверждения импорта. Ledger резервирует до 50 мс (не более 10% RPC-дедлайна) для отмены SQL и передачи итоговой сводки.

Установите protoc (например, пакет protobuf-compiler в Linux или официальный архив для Windows), затем плагины:

```sh
make tools
export PATH="$(go env GOPATH)/bin:$PATH"
make proto
```

Если задан GOBIN, добавьте в PATH его. Ручные команды из homework-12:

```sh
protoc -I ./proto --go_out=./ledger --go_opt=paths=source_relative --go-grpc_out=./ledger --go-grpc_opt=paths=source_relative ledger/v1/ledger.proto
protoc -I ./proto --go_out=./gateway --go_opt=paths=source_relative --go_opt=Mledger/v1/ledger.proto=homework-12/gateway/ledger/v1 --go-grpc_out=./gateway --go-grpc_opt=paths=source_relative --go-grpc_opt=Mledger/v1/ledger.proto=homework-12/gateway/ledger/v1 ledger/v1/ledger.proto
```

M-параметры второй команды задают Gateway собственный Go import path. Отдельный общий модуль не нужен. Оба generated-пакета имеют одинаковый protobuf-контракт, но никогда не импортируются в один процесс: Gateway не импортирует модуль Ledger. После изменения proto выполните make proto и закоммитьте четыре сгенерированных файла вместе с исходной схемой.

## Коды ошибок

| Ошибка Ledger | gRPC | HTTP |
|---|---|---|
| Неверная сумма, категория, дата или период | InvalidArgument | 400, {"error":"описание"} |
| Превышен бюджет | FailedPrecondition (также поддержан Aborted с budget exceeded) | 409, {"error":"budget exceeded"} |
| Истёк дедлайн / отменён контекст | DeadlineExceeded / Canceled | 504, {"error":"request timeout"} |
| Внутренняя ошибка / недоступность Ledger | Internal / Unavailable | 500, {"error":"internal server error"} |

Ответы /api и /ready имеют Content-Type: application/json; charset=utf-8. Детали SQL и подключения не возвращаются клиенту. Ошибки отдельных bulk-элементов остаются частью сводки с кодом 200, а не превращают весь запрос в 400/409.

## HTTP-проверки

### PowerShell (пустая БД)

```powershell
Invoke-RestMethod http://localhost:8080/ping
Invoke-RestMethod http://localhost:8080/ready
Invoke-RestMethod -Method Post -Uri http://localhost:8080/api/budgets -ContentType 'application/json' -Body '{"category":"food","limit":500}'
Invoke-RestMethod -Method Post -Uri http://localhost:8080/api/transactions -ContentType 'application/json' -Body '{"amount":450,"category":"food","description":"lunch","date":"2026-12-05"}'
Invoke-RestMethod http://localhost:8080/api/budgets
Invoke-RestMethod http://localhost:8080/api/transactions
Invoke-RestMethod 'http://localhost:8080/api/reports/summary?from=2026-12-01&to=2026-12-31' | ConvertTo-Json -Depth 5
$body = '[{"amount":10,"category":"food","date":"2026-12-05"},{"amount":0,"category":"food","date":"2026-12-05"}]'
Invoke-RestMethod -Method Post -Uri 'http://localhost:8080/api/transactions/bulk?workers=2' -ContentType 'application/json' -Body $body | ConvertTo-Json -Depth 5
```

Создание — 201, чтение — 200. Отчёт до bulk содержит food=450. Bulk: accepted=1, rejected=1, unprocessed=0; index=1 отклонён из-за нулевой суммы. Повторные POST создают новые расходы, поэтому могут исчерпать бюджет. check.ps1 использует уникальную категорию и подходит для повторных проверок.

### cURL (Bash)

```sh
curl -i http://localhost:8080/ping
curl -i http://localhost:8080/ready
curl -i -X POST http://localhost:8080/api/budgets -H 'Content-Type: application/json' -d '{"category":"food","limit":500}'
curl -i http://localhost:8080/api/budgets
curl -i -X POST http://localhost:8080/api/transactions -H 'Content-Type: application/json' -d '{"amount":450,"category":"food","description":"lunch","date":"2026-12-05"}'
curl -i http://localhost:8080/api/transactions
curl -i 'http://localhost:8080/api/reports/summary?from=2026-12-01&to=2026-12-31'
curl -i -X POST 'http://localhost:8080/api/transactions/bulk?workers=2' -H 'Content-Type: application/json' -d '[{"amount":10,"category":"food","date":"2026-12-05"},{"amount":0,"category":"food","date":"2026-12-05"}]'
# Неверная дата → 400:
curl -i -X POST http://localhost:8080/api/transactions -H 'Content-Type: application/json' -d '{"amount":1,"category":"food","date":"bad"}'
# После расхода 450 и bulk на 10 следующий расход 100 → 409:
curl -i -X POST http://localhost:8080/api/transactions -H 'Content-Type: application/json' -d '{"amount":100,"category":"food","date":"2026-12-05"}'
```

В Windows используйте curl.exe, если нужны cURL и HTTP-статусы, или Invoke-RestMethod выше.

## Проверка таймаута bulk

Из homework-12 в PowerShell:

```powershell
$env:REQUEST_TIMEOUT = '350ms'
$env:BULK_WORK_DELAY = '200ms'
docker compose up -d --force-recreate --wait ledger gateway
$body = '[{"amount":1,"category":"cancel-demo","date":"2026-12-05"},{"amount":1,"category":"cancel-demo","date":"2026-12-05"},{"amount":1,"category":"cancel-demo","date":"2026-12-05"},{"amount":1,"category":"cancel-demo","date":"2026-12-05"},{"amount":1,"category":"cancel-demo","date":"2026-12-05"}]'
Invoke-RestMethod -Method Post -Uri 'http://localhost:8080/api/transactions/bulk?workers=1' -ContentType 'application/json' -Body $body
```

Ожидается 504 и частичная сводка, обычно accepted=1, rejected=0, unprocessed=4. PowerShell отображает 504 как исключение с JSON в сообщении. При разрыве сети/отмене клиента сводка содержит последний полученный снимок: результат SQL, завершившегося одновременно с разрывом, может ещё не дойти до Gateway. Это ограничение передачи подтверждений по сети; отменённый импорт не откатывает ранее сохранённые транзакции, повторять его целиком без проверки записей нельзя.

Вернуть настройки:

```powershell
Remove-Item Env:REQUEST_TIMEOUT, Env:BULK_WORK_DELAY -ErrorAction SilentlyContinue
docker compose up -d --force-recreate --wait ledger gateway
```

Для отчёта можно задать REPORT_WORK_DELAY=800ms и REQUEST_TIMEOUT=400ms: получите 504, в Ledger будут видны отмена расчёта и остановка heartbeat. После демонстрации уберите обе переменные и пересоздайте приложения. Задержка отчёта отключает cache hit для повторяемости проверки.

## Остановка

```sh
docker compose down
# или make compose-down
```

Volume PostgreSQL сохраняется. `down -v` удаляет данные. Необязательная инструкция для VM — gateway/README_DEPLOY.md.
