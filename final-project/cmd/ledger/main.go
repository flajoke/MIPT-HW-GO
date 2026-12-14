package main

import (
	pb "cashcraft/gen/cashcraft/v1"
	"cashcraft/internal/cache"
	"cashcraft/internal/config"
	"cashcraft/internal/ledger"
	ledgerpg "cashcraft/internal/ledger/repository/pg"
	"cashcraft/internal/rpc"
	"cashcraft/internal/storage"
	"cashcraft/internal/token"
	"context"
	"google.golang.org/grpc"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"log"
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
	c, e := cache.Open(ctx, config.String("REDIS_ADDR", "localhost:6379"), os.Getenv("REDIS_PASSWORD"), index)
	if e != nil {
		log.Fatal(e)
	}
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
	service := ledger.New(ledgerpg.New(db), c, reportTTL, budgetTTL)
	server := grpc.NewServer(grpc.MaxRecvMsgSize(rpc.MaxMessage), grpc.MaxSendMsgSize(rpc.MaxMessage), grpc.UnaryInterceptor(rpc.Interceptor(tokens)))
	pb.RegisterLedgerServiceServer(server, &rpc.Ledger{Service: service})
	healthpb.RegisterHealthServer(server, &rpc.Health{Ready: func(ctx context.Context) error {
		if e := db.PingContext(ctx); e != nil {
			return e
		}
		return c.Client.Ping(ctx).Err()
	}})
	rpc.Serve(server, config.String("LEDGER_LISTEN", ":50051"))
}
