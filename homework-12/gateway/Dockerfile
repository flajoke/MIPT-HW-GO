# syntax=docker/dockerfile:1
FROM golang:1.26-alpine AS builder
WORKDIR /src/gateway
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -buildvcs=false -trimpath -ldflags="-s -w" -o /out/gateway .

FROM alpine:3.24 AS runner
RUN apk add --no-cache ca-certificates \
    && addgroup -S app && adduser -S -G app -u 10001 app
WORKDIR /app
COPY --from=builder --chown=app:app /out/gateway ./gateway
USER app:app
EXPOSE 8080
ENTRYPOINT ["/app/gateway"]
