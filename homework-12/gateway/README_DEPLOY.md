# Чек-лист запуска на Linux VM (необязательный)

Инструкция предназначена для VM с уже установленными Docker Engine, Compose v2, Git и GNU Make. Пример: Ubuntu 24.04+, 2 vCPU, 2 ГБ RAM и публичный IP. Установку Docker выполните по официальной инструкции для своей ОС: https://docs.docker.com/engine/install/ubuntu/ . Проверка: `docker info` и `docker compose version`. Доступ к Docker должен быть уже настроен.

Из локального терминала:

```sh
ssh USER@VM_IP
```

На VM:

```sh
git clone https://github.com/flajoke/MIPT-HW-GO.git cashapp
cd cashapp/homework-12
cp .env.example .env
nano .env
```

В .env задайте новый пароль в POSTGRES_PASSWORD и DATABASE_URL (с percent-encoding в URL), LEDGER_ADDR=ledger:50051 и GATEWAY_BIND_ADDR=0.0.0.0. Базу оставьте на DB_BIND_ADDR=127.0.0.1. gRPC и Redis не публикуются. При активном UFW разрешите HTTP-порт, сохранив действующее правило доступа по SSH:

```sh
sudo ufw allow 8080/tcp
make compose-up
docker compose ps
docker compose logs --tail 50 ledger gateway
```

make compose-up сам запускает БД, ждёт готовности, применяет миграции и запускает Ledger/Gateway. Снаружи VM:

```sh
curl http://VM_IP:8080/ping
curl http://VM_IP:8080/ready
curl http://VM_IP:8080/api/transactions
```

Остановка на VM: `make compose-down`. Данные PostgreSQL сохраняются. Это учебный стенд без аутентификации и TLS; для публичной эксплуатации потребуются HTTPS и ограничение доступа к операциям API. Развёртывание на конкретной VM в рамках подготовки файлов не выполнялось.
