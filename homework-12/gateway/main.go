package main

import (
	"context"
	"errors"
	"fmt"
	"homework-12/gateway/internal/api"
	"homework-12/gateway/internal/ledgerclient"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
func duration(key, fallback string) (time.Duration, error) {
	d, err := time.ParseDuration(env(key, fallback))
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration", key)
	}
	return d, nil
}
func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
func run() error {
	readyTimeout, err := duration("READY_TIMEOUT", "1s")
	if err != nil {
		return err
	}
	timeout, err := duration("REQUEST_TIMEOUT", "2s")
	if err != nil {
		return err
	}
	startup, err := duration("STARTUP_TIMEOUT", "10s")
	if err != nil {
		return err
	}
	shutdown, err := duration("SHUTDOWN_TIMEOUT", "5s")
	if err != nil {
		return err
	}
	port := env("HTTP_PORT", "8080")
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return errors.New("HTTP_PORT must be 1..65535")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	start, cancel := context.WithTimeout(ctx, startup)
	addr := env("LEDGER_ADDR", "localhost:50051")
	client, err := ledgerclient.Open(start, addr)
	cancel()
	if err != nil {
		return err
	}
	defer client.Close()
	log.Printf("Gateway: connected to Ledger at %s", addr)
	server := &http.Server{Addr: net.JoinHostPort(env("HTTP_HOST", "0.0.0.0"), port), Handler: api.NewHandler(client, timeout, readyTimeout), ReadHeaderTimeout: 5 * time.Second}
	done := make(chan error, 1)
	go func() {
		log.Printf("Gateway HTTP listening on %s (request timeout: %s)", server.Addr, timeout)
		done <- server.ListenAndServe()
	}()
	select {
	case err := <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		client.BeginShutdown()
		log.Print("Gateway: graceful shutdown started")
		closing, cancel := context.WithTimeout(context.Background(), shutdown)
		defer cancel()
		if err := server.Shutdown(closing); err != nil {
			server.Close()
			return err
		}
		err := <-done
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		log.Print("Gateway: stopped")
		return nil
	}
}
