# CashCraft — система аналитики личных трат

**Автор:** Лукьянчук Владислав Данилович.

**Google Таблица:** [CashCraft](https://docs.google.com/spreadsheets/d/1qCa0KFpIW4NU-WUZWF8hV_4Mo0SEDWCCk1vWeQSwDPs/edit?usp=sharing)

**Demo:** Ссылка на видеодемонстрацию приложена к работе в личном кабинете Нетологии. В публичном репозитории запись не размещается, поскольку содержит элементы личного рабочего окружения.

Итоговый проект по Go и нереляционным базам данных. Google Таблицы взаимодействуют с HTTP Gateway; Gateway обращается к Auth и Ledger по gRPC. PostgreSQL хранит пользователей, бюджеты и расходы, Redis кеширует отчёты и списки бюджетов.

## Запуск

Требуются Docker Desktop с Linux containers и Docker Compose v2. При первой сборке нужен интернет. Устанавливать Go, PostgreSQL и Redis отдельно не требуется.

В PowerShell из папки с `docker-compose.yml`:

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\start.ps1
```

Скрипт создаёт `.env` со случайными секретами, собирает сервисы, применяет миграции Goose и ждёт готовности API. Повторный запуск сохраняет `.env` и данные. В Docker работают `db`, `redis`, `ledger`, `auth`, `gateway`; одноразовый `migrate` успешно завершается с кодом 0. Redis запускается отдельно и не блокирует готовность приложения. При его недоступности отчёты и бюджеты читаются из PostgreSQL.

Проверка приложения:

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\demo.ps1
```

Ожидается `ALL CHECKS PASSED.` Проверяются регистрация, вход, бюджет, запись расхода, отказ при превышении лимита, отчёт, CSV-импорт и экспорт. Каждый запуск создаёт отдельного тестового пользователя. Файлы результатов не создаются.

В браузере: `http://localhost:8080/ping` → `pong`, `http://localhost:8080/ready` → `{"status":"ready"}`.

Логи и остановка:

```powershell
docker compose logs --tail=100 ledger auth gateway
docker compose down
```

Данные PostgreSQL остаются в томе. Чтобы запустить проект снова, выполните `start.ps1`. Если порт 8080 занят, измените `GATEWAY_PORT` в `.env`; затем запускайте проверку с параметром `-BaseUrl http://localhost:8081`.

Ручной запуск на другой ОС: скопируйте `.env.example` в `.env`, задайте свои `POSTGRES_PASSWORD` и `JWT_SECRET` (не менее 32 байт), затем выполните:

```sh
docker compose build
docker compose up -d redis
docker compose up --no-build -d --wait --wait-timeout 240 gateway
```

Последняя команда запускает Gateway с обязательными зависимостями: PostgreSQL, миграциями, Auth и Ledger. Она не запускает Redis и не ждёт его healthcheck; её можно выполнить и при ошибке запуска Redis.

## API

Контракт OpenAPI находится в `docs/openapi.yaml` и доступен у запущенного сервиса по `/openapi.yaml`. Ошибки имеют формат `{"error":"сообщение"}`.

| Метод | Маршрут | Назначение |
|---|---|---|
| POST | `/api/auth/register` | Регистрация: email и password |
| POST | `/api/auth/login` | Получение access_token |
| POST / GET | `/api/budgets` | Установка / список бюджетов |
| POST / GET | `/api/transactions` | Добавление / список расходов |
| GET | `/api/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD` | Итоги и процент использования бюджета |
| GET | `/api/transactions/export.csv` | Экспорт расходов |
| POST | `/api/transactions/import.csv?workers=4` | Импорт CSV |
| POST | `/api/transactions/bulk?workers=4` | Конкурентный импорт JSON-массива |

Прикладные маршруты защищены `Authorization: Bearer <access_token>`. Регистрация, вход, `/ping`, `/ready` и OpenAPI доступны без токена. JWT проверяется в Gateway и повторно в Ledger. Данные изолированы по пользователю; пароли хранятся как bcrypt-хеши.

Пример PowerShell:

```powershell
$base = 'http://localhost:8080'
$credentials = @{ email='student@example.com'; password='Student-password-2026' } | ConvertTo-Json
Invoke-RestMethod -Method Post "$base/api/auth/register" -ContentType 'application/json' -Body $credentials
$token = (Invoke-RestMethod -Method Post "$base/api/auth/login" -ContentType 'application/json' -Body $credentials).access_token
$headers = @{ Authorization = "Bearer $token" }
Invoke-RestMethod -Method Post "$base/api/budgets" -Headers $headers -ContentType 'application/json' -Body '{"category":"food","limit":1000}'
Invoke-RestMethod -Method Post "$base/api/transactions" -Headers $headers -ContentType 'application/json' -Body '{"amount":125.50,"category":"food","description":"Lunch","date":"2026-12-13"}'
Invoke-RestMethod "$base/api/reports/summary?from=2026-12-01&to=2026-12-31" -Headers $headers
```

Деньги хранятся в целых копейках; JSON и CSV используют рубли. Суммы положительные, до 100 млрд рублей, не более двух знаков после точки. Бюджет действует на расходы категории за всё время; без бюджета лимит отсутствует. Отчёт включает обе граничные даты. Процент = расходы за период / текущий лимит × 100; для категории без бюджета лимит и процент равны `null`.

Превышение лимита возвращает 409 без вставки записи. Проверка суммы и вставка выполняются в SQL-транзакции с advisory-блокировкой по пользователю и категории. Неверные данные → 400, неверный JWT → 401, занятый email → 409, превышение размера → 413, внутренняя ошибка → 500, недоступность сервиса → 503, таймаут → 504.

CSV передаётся в теле запроса с `Content-Type: text/csv`, без multipart. Образец — `samples/transactions.csv`. Заголовок: `amount,category,description,date`; десятичный разделитель — точка. Допустимы UTF-8 BOM и разделитель `;`. Максимум 5 MiB и 10 000 записей.

CSV и bulk обрабатываются пулом из 1–32 воркеров. Результат: `accepted`, `rejected`, `unprocessed`, `errors`. Для CSV `index` — номер записи с заголовком = 1, для bulk — индекс элемента с 0. Успешные строки сохраняются независимо; при отмене уже подтверждённые записи остаются. Не повторяйте POST автоматически: возможны дубликаты.

## Redis

Ledger использует `go-redis/v9`. Настройки: `REDIS_ADDR`, `REDIS_DB`, `REDIS_PASSWORD`, `CACHE_TIMEOUT`, `REPORT_CACHE_TTL`, `BUDGET_CACHE_TTL`. В Compose адрес — `redis:6379`, при нативном запуске по умолчанию — `localhost:6379`. При старте нет обязательного `Ping`: клиент подключается при обращении к кешу и восстанавливает соединения после появления Redis. Readiness Ledger проверяет только PostgreSQL.

Отчёт кешируется в JSON на 30 секунд, бюджеты — на 20 секунд. Ключи содержат пользователя и версию данных:

```text
user:<id>:report:summary:<from>:<to>:dbv<version>
user:<id>:budgets:all:dbv<version>
```

Версия хранится в PostgreSQL (`user_cache_versions`) и увеличивается в той же SQL-транзакции, что и изменение бюджета или добавление расхода. Отклонённая или отменённая запись не меняет версию. Версия читается до расчёта отчёта, старые ключи истекают по TTL. Изменения во время недоступности Redis также меняют версию; после восстановления старые ключи не используются. Суффикс `dbv` отделяет их от ключей предыдущей схемы.

`CACHE_TIMEOUT=150ms` задаёт один общий срок для чтения и записи кеша в рамках запроса. Повторных попыток Redis-команд нет. После ошибки чтения запись в кеш пропускается; если расчёт в БД исчерпал срок, запись также пропускается. Таймаут кеша не отменяет исходный контекст PostgreSQL: клиент получает рассчитанный результат, если БД успела ответить в пределах общего `REQUEST_TIMEOUT`. Ошибка Redis или повреждённый JSON приводят к чтению PostgreSQL.

Для демонстрации вызовите один отчёт дважды, затем список бюджетов дважды. В `docker compose logs --tail=100 ledger` появятся `report cache miss/hit` и `budgets cache miss/hit`. Скрипт `demo.ps1` выполняет эти повторные запросы.

Метрики Prometheus доступны по `http://localhost:9091/metrics` (порт на хосте — `LEDGER_METRICS_PORT`, адрес при нативном запуске Ledger — `METRICS_ADDR`, по умолчанию `:9091`). В Compose порт опубликован только на `127.0.0.1`:

| Метрика | Значение |
|---|---|
| `cashcraft_cache_lookups_total{cache,result}` | Число `hit`, `miss`, `error`, `bypass` для `report` и `budgets` |
| `cashcraft_cache_errors_total{cache,operation}` | Ошибки чтения, записи или сериализации |
| `cashcraft_cache_operation_duration_seconds{cache,operation}` | Гистограмма времени операций |

Пользователи, категории и ключи не входят в метки. Счётчики сбрасываются при перезапуске Ledger; для истории их может собирать Prometheus.

Проверка работы без Redis:

```powershell
docker compose stop redis
docker compose restart ledger
Invoke-RestMethod http://localhost:8080/ready
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\demo.ps1
docker compose start redis
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\demo.ps1
(Invoke-WebRequest http://localhost:9091/metrics -UseBasicParsing).Content
```

После перезапуска дождитесь `/ready`. Оба прогона должны завершиться `ALL CHECKS PASSED.`; после запуска Redis появятся попадания в кеш без перезапуска Ledger.

## Google Таблица

Apps Script выполняется на серверах Google, поэтому ему нужен публичный HTTPS-адрес Gateway. Для локальной демонстрации после установки `cloudflared` запустите в отдельном терминале:

```powershell
cloudflared tunnel --url http://localhost:8080
```

Сохраните выданный HTTPS-адрес; компьютер, Docker и туннель должны оставаться включёнными. После перезапуска адрес может измениться.

1. Создайте пустую личную Google Таблицу → **Расширения → Apps Script**.
2. Вставьте содержимое `google-sheets/Code.gs` в файл `Code.gs`.
3. Добавьте HTML-файл с именем **Login**, вставьте содержимое `google-sheets/Login.html`.
4. В настройках Apps Script включите показ `appsscript.json` и замените его содержимым одноимённого файла из проекта.
5. Сохраните скрипт и обновите страницу таблицы.
6. Выберите **CashCraft → 1. Подготовить листы**, предоставьте разрешения.
7. Выберите **CashCraft → 2. Подключение и вход**, укажите HTTPS-адрес, email и пароль. Для нового пользователя нажмите **Регистрация**.
8. На листе **Бюджеты** задайте категорию `еда`, лимит `1000`, установите флажок **Отправить**. В меню выберите **Отправить новые бюджеты**.
9. На листе **Транзакции** укажите `125,50`, `еда`, `Обед`, `2026-12-13`, установите флажок. Выберите **Отправить новые транзакции**.
10. На листе **Отчёт** задайте период `2026-12-01` — `2026-12-31`, выберите **Обновить отчёт**. Ожидается итог `125,50`, использование бюджета `12,55%`.

Для автоотправки выберите **Включить автоотправку**. После заполнения строки последним действием устанавливайте флажок **Отправить**. Если Google не предоставляет подтверждённый email редактора, используйте ручную отправку через меню. Используйте личную копию таблицы: installable trigger работает от имени создателя.

JWT хранится в пользовательских свойствах Apps Script; пароль не сохраняется. Срок токена — 1 час, после истечения войдите заново. Строки со статусом `Сохранено` повторно не создают расход; для нового расхода добавляйте новую строку. Изменённый бюджет можно отправить снова.

## Тесты и структура

Для разработки нужен Go 1.27. Тесты домена и HTTP, проверка JWT, кеша и отмены worker-pool:

```sh
go test -race -coverprofile=cover.out ./...
go vet ./...
```

Без локальной установки Go можно выполнить в PowerShell:

```powershell
docker run --rm --mount "type=bind,source=$($PWD.Path),target=/src" -w /src golang:1.27 go test -race -coverprofile=cover.out ./...
```

Интеграционный тест `go test -race -tags=integration ./integration -v` использует отдельную тестовую БД из `TEST_DATABASE_URL` и отдельный Redis из `TEST_REDIS_ADDR`. Он проверяет миграции, TTL, конкурентные лимиты, разделение данных, общий таймаут кеша и атомарность версии. Тест временно приостанавливает команды Redis через `CLIENT PAUSE`, поэтому его нельзя направлять в рабочий Redis. Unit-тесты дополнительно проверяют зависшее соединение, сохранение контекста БД, общий срок Get/Set и восстановление кеша. `cover.out` содержит профиль покрытия тестами.

| Каталог | Назначение |
|---|---|
| `cmd/` | Отдельные процессы Gateway, Ledger, Auth, миграции и healthcheck |
| `internal/domain` | Модели и валидация без инфраструктурных зависимостей |
| `internal/ledger`, `internal/auth` | Прикладные сервисы и интерфейсы репозиториев |
| `internal/*/repository/pg` | PostgreSQL-адаптеры |
| `internal/gateway`, `internal/rpc` | HTTP- и gRPC-адаптеры |
| `internal/cache`, `internal/token` | Redis и JWT |
| `internal/metrics` | Метрики кеша Prometheus |
| `migrations/` | SQL-миграции Goose |
| `proto/`, `gen/` | gRPC-контракт и сгенерированный Go-код |
| `google-sheets/` | Интерфейс на Google Apps Script |
