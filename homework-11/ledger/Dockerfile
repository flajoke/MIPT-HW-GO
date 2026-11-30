# syntax=docker/dockerfile:1
FROM golang:1.26-alpine AS builder
WORKDIR /src/ledger
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -buildvcs=false -trimpath -ldflags="-s -w" -o /out/ledger-check ./cmd/check

FROM alpine:3.24 AS runner
RUN apk add --no-cache ca-certificates \
    && addgroup -S app \
    && adduser -S -G app -u 10001 app
WORKDIR /app
COPY --from=builder --chown=app:app /out/ledger-check ./ledger-check
USER app:app
ENTRYPOINT ["/app/ledger-check"]
