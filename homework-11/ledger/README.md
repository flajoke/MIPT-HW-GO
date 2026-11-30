# Ledger

Ledger остаётся библиотекой внутри Gateway. Слои domain/repository/service/app, PostgreSQL, Redis, конкурентные отчёты и worker-pool импорта сохранены.

Dockerfile использует builder Go 1.26 Alpine и runner Alpine 3.24. Собирается статический cmd/check с CGO_ENABLED=0 и -ldflags="-s -w". Бинарник проверяет PostgreSQL, Redis и миграции, закрывает ресурсы и завершается. Самостоятельного сервера Ledger в этой лабе нет, в Compose Ledger не запускается.

Из homework-11: `docker build -f .\ledger\Dockerfile -t cashapp-ledger:hw11 .\ledger`. Gateway получает исходники модуля Ledger через additional build context.

Из ledger: `go test ./... -race`, `go vet ./...`. На Windows для -race требуется C-компилятор.

[Порядок запуска инфраструктуры, явные миграции Goose и проверка образов](../README.md).
