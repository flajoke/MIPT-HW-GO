package main

import (
	"context"
	"errors"
	"fmt"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"homework-12/ledger/internal/app"
	"homework-12/ledger/internal/grpcapi"
	pb "homework-12/ledger/ledger/v1"
	"log"
	"net"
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
	v, err := time.ParseDuration(env(key, fallback))
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration", key)
	}
	return v, nil
}
func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
func run() error {
	port := env("GRPC_PORT", "50051")
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return errors.New("GRPC_PORT must be 1..65535")
	}
	readyTimeout, err := duration("READY_TIMEOUT", "1s")
	if err != nil {
		return err
	}
	if len(os.Args) > 1 && os.Args[1] == "health" {
		return healthcheck(port, readyTimeout)
	}
	startup, err := duration("STARTUP_TIMEOUT", "10s")
	if err != nil {
		return err
	}
	shutdown, err := duration("SHUTDOWN_TIMEOUT", "5s")
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	start, cancel := context.WithTimeout(ctx, startup)
	svc, closeFn, ready, err := app.OpenWithReadiness(start)
	cancel()
	if err != nil {
		return err
	}
	defer closeFn()
	listener, err := net.Listen("tcp", net.JoinHostPort(env("GRPC_HOST", "0.0.0.0"), port))
	if err != nil {
		return err
	}
	defer listener.Close()
	server := grpc.NewServer(grpc.UnaryInterceptor(grpcapi.LogUnary), grpc.StreamInterceptor(grpcapi.LogStream))
	pb.RegisterLedgerServiceServer(server, grpcapi.New(svc))
	health := &grpcapi.Health{CheckDependencies: ready, Timeout: readyTimeout}
	healthpb.RegisterHealthServer(server, health)
	done := make(chan error, 1)
	go func() { log.Printf("Ledger gRPC listening on %s", listener.Addr()); done <- server.Serve(listener) }()
	select {
	case err := <-done:
		if !errors.Is(err, grpc.ErrServerStopped) {
			return err
		}
		return nil
	case <-ctx.Done():
		health.BeginShutdown()
		log.Print("Ledger: graceful shutdown started")
		drained := make(chan struct{})
		go func() { server.GracefulStop(); close(drained) }()
		timer := time.NewTimer(shutdown)
		defer timer.Stop()
		select {
		case <-drained:
		case <-timer.C:
			log.Print("Ledger: shutdown timeout, stopping RPCs")
			server.Stop()
			<-drained
		}
		err := <-done
		if err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			return err
		}
		log.Print("Ledger: stopped")
		return nil
	}
}
func healthcheck(port string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	conn, err := grpc.NewClient(net.JoinHostPort("127.0.0.1", port), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return err
	}
	defer conn.Close()
	r, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{Service: pb.LedgerService_ServiceDesc.ServiceName})
	if err != nil {
		return err
	}
	if r.Status != healthpb.HealthCheckResponse_SERVING {
		return errors.New("Ledger not ready")
	}
	return nil
}
