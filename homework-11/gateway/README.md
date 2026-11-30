# Gateway

Multi-stage Dockerfile: Go 1.26 Alpine → Alpine 3.24, CGO_ENABLED=0, -ldflags="-s -w", непривилегированный пользователь. Порт 8080. GET /ping возвращает text/plain pong; остальные API сохраняют JSON-контракты.

Основной build context — ./gateway. Ledger передаётся именованным контекстом из ./ledger; внутри builder восстанавливается соседний путь для replace => ../ledger. В Compose указаны additional_contexts и depends_on на healthy db/redis. Healthcheck Gateway вызывает wget на /ping.

Из homework-11: запустите db/redis, примените Goose с компьютера, выполните `docker compose build gateway` и `docker compose up -d --wait gateway`. Проверка — `powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\check.ps1`.

[Подробные команды build/run/stop, миграции, переменные окружения и cURL](../README.md).
