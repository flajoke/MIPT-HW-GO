package grpcapi

import (
	"context"
	"errors"
	"fmt"
	"google.golang.org/grpc/codes"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"homework-12/ledger/internal/domain"
	pb "homework-12/ledger/ledger/v1"
	"testing"
	"time"
)

type fakeService struct {
	err      error
	seen     domain.Transaction
	budget   domain.Budget
	deadline bool
}

func (s *fakeService) SetBudget(_ context.Context, b domain.Budget) error { s.budget = b; return s.err }
func (s *fakeService) ListBudgets(context.Context) ([]domain.Budget, error) {
	return []domain.Budget{{Category: "food", Limit: 500}}, s.err
}
func (s *fakeService) AddTransaction(ctx context.Context, t domain.Transaction) (domain.Transaction, error) {
	s.seen = t
	_, s.deadline = ctx.Deadline()
	t.ID = 7
	return t, s.err
}
func (s *fakeService) ListTransactions(context.Context) ([]domain.Transaction, error) {
	return []domain.Transaction{{ID: 7, Amount: 450, Category: "food", Date: "2026-12-05"}}, s.err
}
func (s *fakeService) GetReportSummary(_ context.Context, from, to string) (domain.ReportSummary, error) {
	return domain.ReportSummary{From: from, To: to, Total: 450, Categories: []domain.CategorySummary{{Category: "food", Amount: 450}}}, s.err
}
func (s *fakeService) ImportTransactions(context.Context, []domain.Transaction, int) (domain.BulkResult, error) {
	return domain.BulkResult{}, s.err
}
func TestDomainErrorsToGRPC(t *testing.T) {
	for _, tt := range []struct {
		name    string
		err     error
		code    codes.Code
		message string
	}{
		{"validation", &domain.ValidationError{Err: errors.New("invalid date")}, codes.InvalidArgument, "invalid date"},
		{"budget", fmt.Errorf("wrapped: %w", domain.ErrBudgetExceeded), codes.FailedPrecondition, "budget exceeded"},
		{"timeout", context.DeadlineExceeded, codes.DeadlineExceeded, "request timeout"},
		{"cancel", context.Canceled, codes.Canceled, "request canceled"},
		{"internal", errors.New("private credentials"), codes.Internal, "internal server error"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := New(&fakeService{err: tt.err})
			_, err := s.AddTransaction(context.Background(), &pb.CreateTransactionRequest{})
			if status.Code(err) != tt.code || status.Convert(err).Message() != tt.message {
				t.Fatal(err)
			}
		})
	}
}
func TestRPCConversionsAndContext(t *testing.T) {
	f := &fakeService{}
	s := New(f)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	tx, err := s.AddTransaction(ctx, &pb.CreateTransactionRequest{Amount: 450, Category: "food", Description: "lunch", Date: "2026-12-05"})
	if err != nil || tx.Id != 7 || f.seen.Description != "lunch" || !f.deadline {
		t.Fatal(tx, err, f)
	}
	b, err := s.SetBudget(ctx, &pb.CreateBudgetRequest{Category: "food", Limit: 500})
	if err != nil || b.Limit != 500 || f.budget.Category != "food" {
		t.Fatal(b, err)
	}
	list, err := s.ListBudgets(ctx, &emptypb.Empty{})
	if err != nil || len(list.Budgets) != 1 {
		t.Fatal(list, err)
	}
	txs, err := s.ListTransactions(ctx, &emptypb.Empty{})
	if err != nil || len(txs.Transactions) != 1 || txs.Transactions[0].Id != 7 {
		t.Fatal(txs, err)
	}
	report, err := s.GetReportSummary(ctx, &pb.ReportSummaryRequest{From: "2026-12-01", To: "2026-12-31"})
	if err != nil || report.Totals["food"] != 450 || report.Total != 450 {
		t.Fatal(report, err)
	}
}
func TestReadinessDependenciesAndShutdown(t *testing.T) {
	checks := 0
	h := &Health{CheckDependencies: func(ctx context.Context) error {
		checks++
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("missing health deadline")
		}
		return nil
	}}
	r, err := h.Check(context.Background(), &healthpb.HealthCheckRequest{})
	if err != nil || r.Status != healthpb.HealthCheckResponse_SERVING || checks != 1 {
		t.Fatal(r, err)
	}
	h.CheckDependencies = func(context.Context) error { return errors.New("db down") }
	r, _ = h.Check(context.Background(), &healthpb.HealthCheckRequest{})
	if r.Status != healthpb.HealthCheckResponse_NOT_SERVING {
		t.Fatal(r)
	}
	h.BeginShutdown()
	h.CheckDependencies = func(context.Context) error { t.Fatal("dependency accessed while draining"); return nil }
	r, _ = h.Check(context.Background(), &healthpb.HealthCheckRequest{})
	if r.Status != healthpb.HealthCheckResponse_NOT_SERVING {
		t.Fatal(r)
	}
	if _, err = h.Check(context.Background(), &healthpb.HealthCheckRequest{Service: "unknown"}); status.Code(err) != codes.NotFound {
		t.Fatal(err)
	}
}
