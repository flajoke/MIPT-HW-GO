package grpcapi

import (
	"context"
	"google.golang.org/grpc"
	"google.golang.org/grpc/status"
	"log"
	"time"
)

func LogUnary(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	start := time.Now()
	result, err := handler(ctx, req)
	log.Printf("gRPC %s code=%s duration=%s", info.FullMethod, status.Code(err), time.Since(start))
	return result, err
}
func LogStream(srv any, stream grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
	start := time.Now()
	err := handler(srv, stream)
	log.Printf("gRPC %s code=%s duration=%s", info.FullMethod, status.Code(err), time.Since(start))
	return err
}
