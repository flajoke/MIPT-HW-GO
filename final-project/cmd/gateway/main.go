package main

import (
	"cashcraft/docs"
	pb "cashcraft/gen/cashcraft/v1"
	"cashcraft/internal/config"
	"cashcraft/internal/gateway"
	"cashcraft/internal/token"
	"context"
	"errors"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	tokens, e := token.New(os.Getenv("JWT_SECRET"), time.Hour)
	if e != nil {
		log.Fatal(e)
	}
	timeout, e := config.Duration("REQUEST_TIMEOUT", 15*time.Second)
	if e != nil {
		log.Fatal(e)
	}
	options := []grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(8<<20), grpc.MaxCallSendMsgSize(8<<20))}
	lc, e := grpc.NewClient(config.String("LEDGER_ADDR", "localhost:50051"), options...)
	if e != nil {
		log.Fatal(e)
	}
	defer lc.Close()
	ac, e := grpc.NewClient(config.String("AUTH_ADDR", "localhost:50052"), options...)
	if e != nil {
		log.Fatal(e)
	}
	defer ac.Close()
	a := &gateway.API{Ledger: pb.NewLedgerServiceClient(lc), Auth: pb.NewAuthServiceClient(ac), Tokens: tokens, Timeout: timeout, OpenAPI: docs.OpenAPI, Ready: func(ctx context.Context) error {
		for _, c := range []*grpc.ClientConn{lc, ac} {
			r, e := healthpb.NewHealthClient(c).Check(ctx, &healthpb.HealthCheckRequest{})
			if e != nil {
				return e
			}
			if r.Status != healthpb.HealthCheckResponse_SERVING {
				return errors.New("dependency not ready")
			}
		}
		return nil
	}}
	server := &http.Server{Addr: config.String("HTTP_ADDR", ":8080"), Handler: a.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: timeout + 5*time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		if e := server.Shutdown(shutdown); e != nil {
			log.Printf("shutdown: %v", e)
		}
	}()
	log.Printf("Gateway HTTP listening on %s", server.Addr)
	if e = server.ListenAndServe(); e != nil && !errors.Is(e, http.ErrServerClosed) {
		log.Fatal(e)
	}
}
