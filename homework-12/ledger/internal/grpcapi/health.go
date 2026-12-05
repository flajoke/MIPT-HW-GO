package grpcapi

import (
	"context"
	"google.golang.org/grpc/codes"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	pb "homework-12/ledger/ledger/v1"
	"log"
	"sync/atomic"
	"time"
)

// Health checks the actual storage connections, not just the listening socket.
type Health struct {
	healthpb.UnimplementedHealthServer
	CheckDependencies func(context.Context) error
	Timeout           time.Duration
	draining          atomic.Bool
}

func (h *Health) BeginShutdown() { h.draining.Store(true) }
func (h *Health) Check(ctx context.Context, r *healthpb.HealthCheckRequest) (*healthpb.HealthCheckResponse, error) {
	if r.Service != "" && r.Service != pb.LedgerService_ServiceDesc.ServiceName {
		return nil, status.Error(codes.NotFound, "unknown service")
	}
	state := healthpb.HealthCheckResponse_SERVING
	if h.draining.Load() {
		state = healthpb.HealthCheckResponse_NOT_SERVING
	} else {
		timeout := h.Timeout
		if timeout <= 0 {
			timeout = time.Second
		}
		check, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		if err := h.CheckDependencies(check); err != nil {
			log.Printf("Ledger not ready: %v", err)
			state = healthpb.HealthCheckResponse_NOT_SERVING
		}
	}
	return &healthpb.HealthCheckResponse{Status: state}, nil
}
