package ledgerclient

import (
	"context"
	"errors"
	"fmt"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	pb "homework-12/gateway/ledger/v1"
	"io"
	"sort"
	"sync/atomic"
)

type Client struct {
	conn     *grpc.ClientConn
	rpc      pb.LedgerServiceClient
	health   healthpb.HealthClient
	draining atomic.Bool
}

var _ Service = (*Client)(nil)

// Open waits for an actual health RPC, rather than treating NewClient's lazy
// connection creation as proof that Ledger is available.
func Open(ctx context.Context, addr string, options ...grpc.DialOption) (*Client, error) {
	options = append([]grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())}, options...)
	conn, err := grpc.NewClient(addr, options...)
	if err != nil {
		return nil, fmt.Errorf("Ledger client: %w", err)
	}
	c := &Client{conn: conn, rpc: pb.NewLedgerServiceClient(conn), health: healthpb.NewHealthClient(conn)}
	if err = c.ready(ctx, true); err != nil {
		conn.Close()
		return nil, fmt.Errorf("Ledger %s not ready: %w", addr, err)
	}
	return c, nil
}
func (c *Client) BeginShutdown()                  { c.draining.Store(true) }
func (c *Client) Close() error                    { c.BeginShutdown(); return c.conn.Close() }
func (c *Client) Ready(ctx context.Context) error { return c.ready(ctx, false) }
func (c *Client) ready(ctx context.Context, wait bool) error {
	if c.draining.Load() {
		return errors.New("gateway is shutting down")
	}
	r, err := c.health.Check(ctx, &healthpb.HealthCheckRequest{Service: pb.LedgerService_ServiceDesc.ServiceName}, grpc.WaitForReady(wait))
	if err != nil {
		return err
	}
	if r.Status != healthpb.HealthCheckResponse_SERVING {
		return errors.New("ledger is not serving")
	}
	return nil
}
func rpcError(err error) error {
	if err == nil {
		return nil
	}
	switch status.Code(err) {
	case codes.InvalidArgument:
		return &ValidationError{Err: errors.New(status.Convert(err).Message())}
	case codes.FailedPrecondition, codes.Aborted:
		if status.Convert(err).Message() == "budget exceeded" {
			return ErrBudgetExceeded
		}
	case codes.DeadlineExceeded:
		return context.DeadlineExceeded
	case codes.Canceled:
		return context.Canceled
	}
	return err
}
func request(t Transaction) *pb.CreateTransactionRequest {
	return &pb.CreateTransactionRequest{Amount: t.Amount, Category: t.Category, Description: t.Description, Date: t.Date}
}
func transaction(t *pb.Transaction) Transaction {
	return Transaction{ID: int(t.GetId()), Amount: t.GetAmount(), Category: t.GetCategory(), Description: t.GetDescription(), Date: t.GetDate()}
}
func (c *Client) SetBudget(ctx context.Context, b Budget) error {
	_, err := c.rpc.SetBudget(ctx, &pb.CreateBudgetRequest{Category: b.Category, Limit: b.Limit})
	return rpcError(err)
}
func (c *Client) ListBudgets(ctx context.Context) ([]Budget, error) {
	r, err := c.rpc.ListBudgets(ctx, &emptypb.Empty{})
	if err != nil {
		return nil, rpcError(err)
	}
	out := make([]Budget, 0, len(r.Budgets))
	for _, b := range r.Budgets {
		out = append(out, Budget{Category: b.Category, Limit: b.Limit})
	}
	return out, nil
}
func (c *Client) AddTransaction(ctx context.Context, t Transaction) (Transaction, error) {
	r, err := c.rpc.AddTransaction(ctx, request(t))
	if err != nil {
		return Transaction{}, rpcError(err)
	}
	return transaction(r), nil
}
func (c *Client) ListTransactions(ctx context.Context) ([]Transaction, error) {
	r, err := c.rpc.ListTransactions(ctx, &emptypb.Empty{})
	if err != nil {
		return nil, rpcError(err)
	}
	out := make([]Transaction, 0, len(r.Transactions))
	for _, t := range r.Transactions {
		out = append(out, transaction(t))
	}
	return out, nil
}
func (c *Client) GetReportSummary(ctx context.Context, from, to string) (ReportSummary, error) {
	r, err := c.rpc.GetReportSummary(ctx, &pb.ReportSummaryRequest{From: from, To: to})
	if err != nil {
		return ReportSummary{}, rpcError(err)
	}
	out := ReportSummary{From: r.From, To: r.To, Total: r.Total, Categories: make([]CategorySummary, 0, len(r.Totals))}
	for k, v := range r.Totals {
		out.Categories = append(out.Categories, CategorySummary{Category: k, Amount: v})
	}
	sort.Slice(out.Categories, func(i, j int) bool { return out.Categories[i].Category < out.Categories[j].Category })
	return out, nil
}
func (c *Client) ImportTransactions(ctx context.Context, input []Transaction, workers int) (BulkResult, error) {
	req := &pb.BulkImportRequest{Workers: int32(workers), Transactions: make([]*pb.CreateTransactionRequest, len(input))}
	for i, t := range input {
		req.Transactions[i] = request(t)
	}
	result := BulkResult{Unprocessed: len(input), Errors: make([]BulkError, 0)}
	stream, err := c.rpc.ImportTransactions(ctx, req)
	if err != nil {
		return result, rpcError(err)
	}
	final := false
	for {
		snapshot, err := stream.Recv()
		if err == io.EOF {
			if !final {
				return result, errors.New("Ledger bulk stream ended without final summary")
			}
			return result, nil
		}
		if err != nil {
			return result, rpcError(err)
		}
		result = BulkResult{Accepted: int(snapshot.Accepted), Rejected: int(snapshot.Rejected), Unprocessed: int(snapshot.Unprocessed), Errors: make([]BulkError, 0, len(snapshot.Errors))}
		for _, item := range snapshot.Errors {
			result.Errors = append(result.Errors, BulkError{Index: int(item.Index), Error: item.Error})
		}
		final = snapshot.Final
	}
}
