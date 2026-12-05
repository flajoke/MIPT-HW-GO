# Ledger

Отдельный gRPC-процесс: cmd/ledger, по умолчанию 0.0.0.0:50051. Порт задаёт GRPC_PORT. Слой internal/grpcapi преобразует сообщения и ошибки, бизнес-логика остаётся в internal/service, SQL — в repository/pg. Только этот сервис получает DATABASE_URL и REDIS_*.

Пять unary RPC и потоковый ImportTransactions описаны в ../proto/ledger/v1/ledger.proto. Конкурентный отчёт и bulk выполняются здесь. Стандартный gRPC Health Check проверяет PostgreSQL/Redis; `/app/ledger health` используется Compose. Сигналы запускают GracefulStop с ограниченным ожиданием и освобождением ресурсов.

Из homework-12: `make compose-up`; самостоятельная сборка `docker build -t cashapp-ledger:hw12 ./ledger`. Goose выполняется отдельным явным шагом перед запуском приложений. Внутри фабрики и gRPC-сервера миграций нет.

[Конфигурация, миграции, генерация, тесты и HTTP-проверки](../README.md).
