# Gateway

HTTP-сервис на :8080, gRPC-клиент Ledger. Все операции /api проходят через локальный generated-пакет ledger/v1; нет импорта модуля Ledger, PostgreSQL или Redis. Адрес Ledger задаётся LEDGER_ADDR. Контекст HTTP с REQUEST_TIMEOUT передаётся в gRPC; ответы сохраняют прежние DTO и JSON-контракты.

GET /ping возвращает pong, GET /ready проверяет gRPC Health Ledger с проверками PostgreSQL/Redis. При остановке вызываются http.Server.Shutdown и Close gRPC-соединения. Конфигурация — из окружения; полный пример — ../.env.example.

Из homework-12: `make compose-up` или PowerShell start.ps1, затем check.ps1. Для самостоятельной сборки: `docker build -t cashapp-gateway:hw12 ./gateway`. Сгенерированный код уже включён, дополнительный build context Ledger не нужен.

[Запуск, env, Makefile, proto, HTTP-примеры и таймауты](../README.md).
