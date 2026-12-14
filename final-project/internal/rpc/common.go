package rpc

import (
	"cashcraft/internal/domain"
	"cashcraft/internal/identity"
	"cashcraft/internal/token"
	"context"
	"errors"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"log"
	"strings"
	"time"
)

const MaxMessage = 8 << 20

func Error(e error) error {
	switch {
	case e == nil:
		return nil
	case errors.Is(e, domain.ErrValidation):
		return status.Error(codes.InvalidArgument, e.Error())
	case errors.Is(e, domain.ErrBudgetExceeded):
		return status.Error(codes.FailedPrecondition, "budget exceeded")
	case errors.Is(e, domain.ErrConflict):
		return status.Error(codes.AlreadyExists, "email already registered")
	case errors.Is(e, domain.ErrUnauthorized):
		return status.Error(codes.Unauthenticated, "invalid credentials")
	case errors.Is(e, context.Canceled):
		return status.Error(codes.Canceled, "request canceled")
	case errors.Is(e, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "request timeout")
	default:
		log.Printf("service error: %v", e)
		return status.Error(codes.Internal, "internal server error")
	}
}
func Interceptor(tokens *token.Manager) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		start := time.Now()
		if tokens != nil && !strings.HasPrefix(info.FullMethod, "/grpc.health.v1.Health/") {
			md, _ := metadata.FromIncomingContext(ctx)
			values := md.Get("authorization")
			if len(values) != 1 {
				return nil, status.Error(codes.Unauthenticated, "bearer token required")
			}
			parts := strings.Fields(values[0])
			if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
				return nil, status.Error(codes.Unauthenticated, "bearer token required")
			}
			id, e := tokens.Verify(parts[1])
			if e != nil {
				return nil, status.Error(codes.Unauthenticated, "invalid or expired token")
			}
			ctx = identity.WithUser(ctx, id)
		}
		out, e := next(ctx, req)
		log.Printf("gRPC method=%s code=%s duration=%s", info.FullMethod, status.Code(e), time.Since(start))
		return out, e
	}
}

type Health struct {
	healthpb.UnimplementedHealthServer
	Ready func(context.Context) error
}

func (h *Health) Check(ctx context.Context, _ *healthpb.HealthCheckRequest) (*healthpb.HealthCheckResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if e := h.Ready(ctx); e != nil {
		return &healthpb.HealthCheckResponse{Status: healthpb.HealthCheckResponse_NOT_SERVING}, nil
	}
	return &healthpb.HealthCheckResponse{Status: healthpb.HealthCheckResponse_SERVING}, nil
}
