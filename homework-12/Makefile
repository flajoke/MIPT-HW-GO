GO ?= go
PROTOC ?= protoc
ENV_FILE ?= .env
COMPOSE ?= docker compose --env-file $(ENV_FILE)

.PHONY: build test race vet proto tools migrate-up migrate-down compose-up compose-down logs config

build:
	mkdir -p bin
	cd ledger && CGO_ENABLED=0 $(GO) build -buildvcs=false -trimpath -ldflags="-s -w" -o ../bin/ledger ./cmd/ledger
	cd gateway && CGO_ENABLED=0 $(GO) build -buildvcs=false -trimpath -ldflags="-s -w" -o ../bin/gateway .

test:
	cd ledger && $(GO) test ./...
	cd gateway && $(GO) test ./...

race:
	cd ledger && $(GO) test -race ./...
	cd gateway && $(GO) test -race ./...

vet:
	cd ledger && $(GO) vet ./...
	cd gateway && $(GO) vet ./...

# Pin versions so regeneration is repeatable; protoc itself must be installed.
tools:
	$(GO) install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.11
	$(GO) install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2

proto:
	$(PROTOC) -I ./proto --go_out=./ledger --go_opt=paths=source_relative --go-grpc_out=./ledger --go-grpc_opt=paths=source_relative ledger/v1/ledger.proto
	$(PROTOC) -I ./proto --go_out=./gateway --go_opt=paths=source_relative --go_opt=Mledger/v1/ledger.proto=homework-12/gateway/ledger/v1 --go-grpc_out=./gateway --go-grpc_opt=paths=source_relative --go-grpc_opt=Mledger/v1/ledger.proto=homework-12/gateway/ledger/v1 ledger/v1/ledger.proto

migrate-up:
	$(COMPOSE) up -d --wait db
	$(COMPOSE) run --build --rm migrate up

migrate-down:
	$(COMPOSE) up -d --wait db
	$(COMPOSE) run --build --rm migrate down

# Migrations finish successfully before either application is started.
compose-up: migrate-up
	$(COMPOSE) up -d --build --wait ledger gateway

compose-down:
	$(COMPOSE) down

logs:
	$(COMPOSE) logs -f gateway ledger db

config:
	$(COMPOSE) config --quiet
