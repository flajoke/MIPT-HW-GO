package main

import (
	pb "cashcraft/gen/cashcraft/v1"
	"cashcraft/internal/auth"
	authpg "cashcraft/internal/auth/repository/pg"
	"cashcraft/internal/config"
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
	ttl, e := config.Duration("JWT_TTL", time.Hour)
	if e != nil {
		log.Fatal(e)
	}
	tokens, e := token.New(os.Getenv("JWT_SECRET"), ttl)
	if e != nil {
		log.Fatal(e)
	}
	cost, e := config.Int("BCRYPT_COST", 10)
	if e != nil || cost < 10 || cost > 14 {
		log.Fatal("BCRYPT_COST must be between 10 and 14")
	}
	service, e := auth.New(authpg.New(db), tokens, cost)
	if e != nil {
		log.Fatal(e)
	}
	server := grpc.NewServer(grpc.UnaryInterceptor(rpc.Interceptor(nil)))
	pb.RegisterAuthServiceServer(server, &rpc.Auth{Service: service})
	healthpb.RegisterHealthServer(server, &rpc.Health{Ready: db.PingContext})
	rpc.Serve(server, config.String("AUTH_LISTEN", ":50052"))
}
