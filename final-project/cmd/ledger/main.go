package main

import (
	pb "cashcraft/gen/cashcraft/v1"
	"cashcraft/internal/cache"
	"cashcraft/internal/config"
	"cashcraft/internal/ledger"
	ledgerpg "cashcraft/internal/ledger/repository/pg"
	"cashcraft/internal/metrics"
	"cashcraft/internal/rpc"
	"cashcraft/internal/storage"
	"cashcraft/internal/token"
	"context"
	"errors"
	"google.golang.org/grpc"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, e := storage.Open(ctx, config.DatabaseURL())
	if e != nil {
		log.Fatal(e)
	}
	defer db.Close()
	index, e := config.Int("REDIS_DB", 0)
	if e != nil {
		log.Fatal(e)
	}
	cacheTimeout, e := config.Duration("CACHE_TIMEOUT", ledger.DefaultCacheTimeout)
	if e != nil {
		log.Fatal(e)
	}
	c := cache.New(config.String("REDIS_ADDR", "localhost:6379"), os.Getenv("REDIS_PASSWORD"), index, cacheTimeout)
	defer c.Client.Close()
	reportTTL, e := config.Duration("REPORT_CACHE_TTL", 30*time.Second)
	if e != nil {
		log.Fatal(e)
	}
	budgetTTL, e := config.Duration("BUDGET_CACHE_TTL", 20*time.Second)
	if e != nil {
		log.Fatal(e)
	}
	tokens, e := token.New(os.Getenv("JWT_SECRET"), time.Hour)
	if e != nil {
		log.Fatal(e)
	}
	monitor := metrics.NewCache()
	metricsAddr := config.String("METRICS_ADDR", ":9091")
	listener, e := net.Listen("tcp", metricsAddr)
	if e != nil {
		log.Fatal(e)
	}
	metricsServer := &http.Server{Handler: monitor.Handler(), ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: time.Minute}
	defer metricsServer.Close()
	go func() {
		log.Printf("Ledger metrics listening on %s/metrics", metricsAddr)
		if err := metricsServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("metrics: %v", err)
		}
	}()
	service := ledger.New(ledgerpg.New(db), c, reportTTL, budgetTTL, ledger.Options{CacheTimeout: cacheTimeout, Observer: monitor})
	server := grpc.NewServer(grpc.MaxRecvMsgSize(rpc.MaxMessage), grpc.MaxSendMsgSize(rpc.MaxMessage), grpc.UnaryInterceptor(rpc.Interceptor(tokens)))
	pb.RegisterLedgerServiceServer(server, &rpc.Ledger{Service: service})
	healthpb.RegisterHealthServer(server, &rpc.Health{Ready: db.PingContext})
	rpc.Serve(server, config.String("LEDGER_LISTEN", ":50051"))
}
