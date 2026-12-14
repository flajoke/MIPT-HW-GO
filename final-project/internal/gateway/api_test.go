package gateway

import (
	pb "cashcraft/gen/cashcraft/v1"
	"cashcraft/internal/token"
	"context"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type fakeLedger struct {
	pb.LedgerServiceClient
	err   error
	calls int
}

func (f *fakeLedger) ListBudgets(context.Context, *pb.Empty, ...grpc.CallOption) (*pb.Budgets, error) {
	f.calls++
	return &pb.Budgets{Items: []*pb.Budget{{Category: "food", LimitCents: 12550}}}, f.err
}
func (f *fakeLedger) AddTransaction(_ context.Context, in *pb.Transaction, _ ...grpc.CallOption) (*pb.Transaction, error) {
	f.calls++
	in.Id = 1
	return in, f.err
}
func (f *fakeLedger) ImportCSV(context.Context, *pb.CSVFile, ...grpc.CallOption) (*pb.ImportResult, error) {
	return &pb.ImportResult{Accepted: 1}, f.err
}
func TestHTTP(t *testing.T) {
	tokens, _ := token.New("test-secret-at-least-32-characters-long", time.Hour)
	raw, _, _ := tokens.Issue(1)
	for _, tt := range []struct {
		name, method, path, body, auth string
		code                           int
		err                            error
	}{{"no token", "GET", "/api/budgets", "", "", 401, nil}, {"bad token", "GET", "/api/budgets", "", "Bearer garbage", 401, nil}, {"list", "GET", "/api/budgets", "", "Bearer " + raw, 200, nil}, {"bad JSON", "POST", "/api/transactions", "{", "Bearer " + raw, 400, nil}, {"unknown field", "POST", "/api/transactions", `{"amount":1,"category":"food","date":"2026-12-13","user_id":2}`, "Bearer " + raw, 400, nil}, {"zero", "POST", "/api/transactions", `{"amount":0,"category":"food","date":"2026-12-13"}`, "Bearer " + raw, 400, nil}, {"created", "POST", "/api/transactions", `{"amount":0.29,"category":"food","date":"2026-12-13"}`, "Bearer " + raw, 201, nil}, {"conflict", "POST", "/api/transactions", `{"amount":1,"category":"food","date":"2026-12-13"}`, "Bearer " + raw, 409, status.Error(codes.FailedPrecondition, "budget exceeded")}, {"unavailable", "GET", "/api/budgets", "", "Bearer " + raw, 503, status.Error(codes.Unavailable, "connection detail")}, {"internal", "GET", "/api/budgets", "", "Bearer " + raw, 500, status.Error(codes.Internal, "password=private")}, {"period", "GET", "/api/reports/summary?from=2026-12-31&to=2026-12-01", "", "Bearer " + raw, 400, nil}, {"workers", "POST", "/api/transactions/import.csv?workers=99", "x", "Bearer " + raw, 400, nil}, {"two JSON values", "POST", "/api/transactions", "{} {}", "Bearer " + raw, 400, nil}} {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeLedger{err: tt.err}
			a := &API{Ledger: f, Tokens: tokens}
			w := httptest.NewRecorder()
			r := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			if tt.auth != "" {
				r.Header.Set("Authorization", tt.auth)
			}
			a.Handler().ServeHTTP(w, r)
			if w.Code != tt.code {
				t.Fatalf("got %d: %s", w.Code, w.Body)
			}
			if !strings.Contains(w.Header().Get("Content-Type"), "application/json") {
				t.Fatal(w.Header())
			}
			if strings.Contains(w.Body.String(), "password=private") {
				t.Fatal("leaked internal detail")
			}
			if tt.code == 401 && f.calls != 0 {
				t.Fatal("unauthorized RPC")
			}
		})
	}
}
func TestPublicAndLimits(t *testing.T) {
	tokens, _ := token.New("test-secret-at-least-32-characters-long", time.Hour)
	a := &API{Tokens: tokens}
	h := a.Handler()
	for _, path := range []string{"/ping", "/ready"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != 200 {
			t.Fatal(path, w.Code)
		}
	}
	raw, _, _ := tokens.Issue(1)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/transactions/import.csv", strings.NewReader(strings.Repeat("a", (5<<20)+1)))
	r.Header.Set("Authorization", "Bearer "+raw)
	h.ServeHTTP(w, r)
	if w.Code != 413 {
		t.Fatal(w.Code)
	}
}
func TestGRPCErrorMapping(t *testing.T) {
	for _, tt := range []struct {
		code codes.Code
		http int
	}{{codes.InvalidArgument, 400}, {codes.Unauthenticated, 401}, {codes.PermissionDenied, 403}, {codes.NotFound, 404}, {codes.AlreadyExists, 409}, {codes.DeadlineExceeded, 504}, {codes.Canceled, 504}, {codes.ResourceExhausted, 413}, {codes.Unavailable, 503}, {codes.Internal, 500}} {
		w := httptest.NewRecorder()
		serviceError(w, status.Error(tt.code, "detail"))
		if w.Code != tt.http {
			t.Fatal(tt, w.Code)
		}
	}
}
