# syntax=docker/dockerfile:1
FROM golang:1.26-alpine AS builder
ENV CGO_ENABLED=0
RUN go install -tags 'no_clickhouse no_libsql no_mssql no_mysql no_sqlite3 no_vertica no_ydb' github.com/pressly/goose/v3/cmd/goose@v3.22.1
FROM alpine:3.24
RUN apk add --no-cache ca-certificates
COPY --from=builder /go/bin/goose /app/goose
ENTRYPOINT ["/app/goose"]
