// Package grpcapi is Ledger's external transport; business rules stay in service.
package grpcapi

import (
	"context"
	"errors"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"homework-12/ledger/internal/domain"
	"homework-12/ledger/internal/service"
	pb "homework-12/ledger/ledger/v1"
	"log"
	"time"
)

type Server struct {
	pb.UnimplementedLedgerServiceServer
	service service.Service
}

func New(s service.Service) *Server { return &Server{service: s} }
func rpcError(err error) error {
	if err == nil {
		return nil
	}
	var validation *domain.ValidationError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "request timeout")
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "request canceled")
	case errors.As(err, &validation):
		return status.Error(codes.InvalidArgument, validation.Error())
	case errors.Is(err, domain.ErrBudgetExceeded):
		return status.Error(codes.FailedPrecondition, "budget exceeded")
	default:
		log.Printf("Ledger RPC error: %v", err)
		return status.Error(codes.Internal, "internal server error")
	}
}
func transaction(t domain.Transaction) *pb.Transaction {
	return &pb.Transaction{Id: int64(t.ID), Amount: t.Amount, Category: t.Category, Description: t.Description, Date: t.Date}
}
func input(r *pb.CreateTransactionRequest) domain.Transaction {
	return domain.Transaction{Amount: r.GetAmount(), Category: r.GetCategory(), Description: r.GetDescription(), Date: r.GetDate()}
}
func (s *Server) AddTransaction(ctx context.Context, r *pb.CreateTransactionRequest) (*pb.Transaction, error) {
	t, err := s.service.AddTransaction(ctx, input(r))
	if err != nil {
		return nil, rpcError(err)
	}
	return transaction(t), nil
}
func (s *Server) ListTransactions(ctx context.Context, _ *emptypb.Empty) (*pb.ListTransactionsResponse, error) {
	values, err := s.service.ListTransactions(ctx)
	if err != nil {
		return nil, rpcError(err)
	}
	r := &pb.ListTransactionsResponse{Transactions: make([]*pb.Transaction, 0, len(values))}
	for _, v := range values {
		r.Transactions = append(r.Transactions, transaction(v))
	}
	return r, nil
}
func (s *Server) SetBudget(ctx context.Context, r *pb.CreateBudgetRequest) (*pb.Budget, error) {
	b := domain.Budget{Category: r.GetCategory(), Limit: r.GetLimit()}
	if err := s.service.SetBudget(ctx, b); err != nil {
		return nil, rpcError(err)
	}
	return &pb.Budget{Category: b.Category, Limit: b.Limit}, nil
}
func (s *Server) ListBudgets(ctx context.Context, _ *emptypb.Empty) (*pb.ListBudgetsResponse, error) {
	values, err := s.service.ListBudgets(ctx)
	if err != nil {
		return nil, rpcError(err)
	}
	r := &pb.ListBudgetsResponse{Budgets: make([]*pb.Budget, 0, len(values))}
	for _, v := range values {
		r.Budgets = append(r.Budgets, &pb.Budget{Category: v.Category, Limit: v.Limit})
	}
	return r, nil
}
func (s *Server) GetReportSummary(ctx context.Context, r *pb.ReportSummaryRequest) (*pb.ReportSummaryResponse, error) {
	report, err := s.service.GetReportSummary(ctx, r.GetFrom(), r.GetTo())
	if err != nil {
		return nil, rpcError(err)
	}
	totals := make(map[string]float64, len(report.Categories))
	for _, v := range report.Categories {
		totals[v.Category] = v.Amount
	}
	return &pb.ReportSummaryResponse{From: report.From, To: report.To, Total: report.Total, Totals: totals}, nil
}
func summary(r domain.BulkResult, final bool) *pb.BulkImportResponse {
	out := &pb.BulkImportResponse{Accepted: int32(r.Accepted), Rejected: int32(r.Rejected), Unprocessed: int32(r.Unprocessed), Final: final, Errors: make([]*pb.BulkError, 0, len(r.Errors))}
	for _, e := range r.Errors {
		out.Errors = append(out.Errors, &pb.BulkError{Index: int32(e.Index), Error: e.Error})
	}
	return out
}
func (s *Server) ImportTransactions(r *pb.BulkImportRequest, stream grpc.ServerStreamingServer[pb.BulkImportResponse]) error {
	ctx, cancel := context.WithCancel(stream.Context())
	defer cancel()
	// Leave a small part of the RPC deadline for SQL cancellation and the final
	// accounting frame. No work continues after the HTTP deadline.
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline)
		reserve := remaining / 10
		if reserve > 50*time.Millisecond {
			reserve = 50 * time.Millisecond
		}
		work, stop := context.WithDeadline(ctx, deadline.Add(-reserve))
		defer stop()
		ctx = work
	}
	values := make([]domain.Transaction, len(r.Transactions))
	for i, t := range r.Transactions {
		values[i] = input(t)
	}
	if err := stream.Send(summary(domain.BulkResult{Unprocessed: len(values)}, false)); err != nil {
		return err
	}
	var result domain.BulkResult
	var err, sendErr error
	if progress, ok := s.service.(interface {
		ImportTransactionsProgress(context.Context, []domain.Transaction, int, func(domain.BulkResult)) (domain.BulkResult, error)
	}); ok {
		result, err = progress.ImportTransactionsProgress(ctx, values, int(r.Workers), func(snapshot domain.BulkResult) {
			if sendErr != nil {
				return
			}
			if e := stream.Send(summary(snapshot, false)); e != nil {
				sendErr = e
				cancel()
			}
		})
	} else {
		result, err = s.service.ImportTransactions(ctx, values, int(r.Workers))
	}
	if sendErr != nil {
		return sendErr
	}
	if e := stream.Send(summary(result, true)); e != nil {
		return e
	}
	return rpcError(err)
}
