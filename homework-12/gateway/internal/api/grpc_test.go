package api

import (
	"context"
	"encoding/json"
	"errors"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/emptypb"
	client "homework-12/gateway/internal/ledgerclient"
	pb "homework-12/gateway/ledger/v1"
	"net"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type wireServer struct {
	pb.UnimplementedLedgerServiceServer
	code        codes.Code
	active      atomic.Int32
	sawDeadline atomic.Bool
}

func (s *wireServer) AddTransaction(ctx context.Context, r *pb.CreateTransactionRequest) (*pb.Transaction, error) {
	_, deadline := ctx.Deadline()
	s.sawDeadline.Store(deadline)
	if s.code == codes.DeadlineExceeded {
		s.active.Add(1)
		defer s.active.Add(-1)
		<-ctx.Done()
		return nil, status.FromContextError(ctx.Err()).Err()
	}
	if s.code != codes.OK {
		message := "private database details"
		if s.code == codes.InvalidArgument {
			message = "invalid amount"
		}
		if s.code == codes.FailedPrecondition || s.code == codes.Aborted {
			message = "budget exceeded"
		}
		return nil, status.Error(s.code, message)
	}
	return &pb.Transaction{Id: 42, Amount: r.Amount, Category: r.Category, Description: r.Description, Date: r.Date}, nil
}
func (s *wireServer) ListTransactions(context.Context, *emptypb.Empty) (*pb.ListTransactionsResponse, error) {
	return &pb.ListTransactionsResponse{}, nil
}
func (s *wireServer) SetBudget(_ context.Context, r *pb.CreateBudgetRequest) (*pb.Budget, error) {
	return &pb.Budget{Category: r.Category, Limit: r.Limit}, nil
}
func (s *wireServer) ListBudgets(context.Context, *emptypb.Empty) (*pb.ListBudgetsResponse, error) {
	return &pb.ListBudgetsResponse{Budgets: []*pb.Budget{{Category: "food", Limit: 500}}}, nil
}
func (s *wireServer) GetReportSummary(_ context.Context, r *pb.ReportSummaryRequest) (*pb.ReportSummaryResponse, error) {
	return &pb.ReportSummaryResponse{From: r.From, To: r.To, Total: 450, Totals: map[string]float64{"food": 450}}, nil
}
func (s *wireServer) ImportTransactions(r *pb.BulkImportRequest, stream grpc.ServerStreamingServer[pb.BulkImportResponse]) error {
	result := &pb.BulkImportResponse{Accepted: 1, Unprocessed: int32(len(r.Transactions) - 1)}
	if s.code == codes.DeadlineExceeded {
		if err := stream.Send(result); err != nil {
			return err
		}
		<-stream.Context().Done()
		return status.FromContextError(stream.Context().Err()).Err()
	}
	result.Unprocessed = 0
	result.Rejected = 1
	result.Errors = []*pb.BulkError{{Index: 1, Error: "invalid amount"}}
	result.Final = true
	return stream.Send(result)
}
func wireClient(t *testing.T, s *wireServer) *client.Client {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	pb.RegisterLedgerServiceServer(server, s)
	h := health.NewServer()
	h.SetServingStatus(pb.LedgerService_ServiceDesc.ServiceName, healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(server, h)
	go server.Serve(listener)
	t.Cleanup(func() { server.Stop(); listener.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	c, err := client.Open(ctx, "passthrough:///test", grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}
func TestHTTPThroughGRPC(t *testing.T) {
	s := &wireServer{}
	c := wireClient(t, s)
	h := NewHandler(c)
	w := call(t, h, "POST", "/api/transactions", `{"amount":450,"category":"food","date":"2026-12-05"}`, 201)
	var tx TransactionResponse
	if err := json.Unmarshal(w.Body.Bytes(), &tx); err != nil || tx.ID != 42 || tx.Amount != 450 || !s.sawDeadline.Load() {
		t.Fatal(tx, err)
	}
	call(t, h, "POST", "/api/budgets", `{"category":"food","limit":500}`, 201)
	call(t, h, "GET", "/api/budgets", "", 200)
	w = call(t, h, "GET", "/api/transactions", "", 200)
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatal(w.Body.String())
	}
	w = call(t, h, "GET", "/api/reports/summary?from=2026-12-01&to=2026-12-31", "", 200)
	var report client.ReportSummary
	json.Unmarshal(w.Body.Bytes(), &report)
	if report.Total != 450 || len(report.Categories) != 1 || report.From != "2026-12-01" {
		t.Fatal(report)
	}
	bulkCall(t, h, "/api/transactions/bulk?workers=2", `[{},{}]`, 200)
	call(t, h, "GET", "/ready", "", 200)
	c.BeginShutdown()
	call(t, h, "GET", "/ready", "", 503)
}
func TestGRPCStatusToHTTP(t *testing.T) {
	for _, tt := range []struct {
		code codes.Code
		http int
	}{{codes.InvalidArgument, 400}, {codes.FailedPrecondition, 409}, {codes.Aborted, 409}, {codes.Internal, 500}, {codes.Unavailable, 500}, {codes.DeadlineExceeded, 504}} {
		t.Run(tt.code.String(), func(t *testing.T) {
			s := &wireServer{code: tt.code}
			c := wireClient(t, s)
			call(t, NewHandler(c, 30*time.Millisecond), "POST", "/api/transactions", `{"amount":1,"category":"food","date":"2026-12-05"}`, tt.http)
			// A server can observe cancellation slightly after the client receives 504.
			deadline := time.Now().Add(time.Second)
			for s.active.Load() != 0 && time.Now().Before(deadline) {
				time.Sleep(time.Millisecond)
			}
			if s.active.Load() != 0 {
				t.Fatal("RPC worker remained active")
			}
		})
	}
}
func TestBulkGRPCDeadlineKeepsProgress(t *testing.T) {
	c := wireClient(t, &wireServer{code: codes.DeadlineExceeded})
	r := bulkCall(t, NewHandler(c, 40*time.Millisecond), "/api/transactions/bulk?workers=1", `[{},{},{}]`, 504)
	if string(r["accepted"]) != "1" || string(r["unprocessed"]) != "2" {
		t.Fatal(r)
	}
}
func TestClientStartupRequiresHealth(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.Open(ctx, "127.0.0.1:1"); err == nil {
		t.Fatal("unavailable Ledger accepted at startup")
	}
}
func TestReadyDownButPingAlive(t *testing.T) {
	s := &readyStub{err: errors.New("storage down")}
	h := NewHandler(s)
	call(t, h, "GET", "/ready", "", 503)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/ping", nil))
	if w.Code != 200 || w.Body.String() != "pong" {
		t.Fatal(w.Code)
	}
}

type readyStub struct {
	stubService
	err error
}

func (s *readyStub) Ready(context.Context) error { return s.err }
