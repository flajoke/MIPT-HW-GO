// Package gateway adapts HTTP requests to internal gRPC contracts.
package gateway

import (
	pb "cashcraft/gen/cashcraft/v1"
	"cashcraft/internal/domain"
	"cashcraft/internal/token"
	"context"
	"encoding/json"
	"errors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type API struct {
	Ledger  pb.LedgerServiceClient
	Auth    pb.AuthServiceClient
	Tokens  *token.Manager
	Ready   func(context.Context) error
	Timeout time.Duration
	OpenAPI []byte
}

func (a *API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ping", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, "pong")
	})
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, c := context.WithTimeout(r.Context(), 2*time.Second)
		defer c()
		if a.Ready != nil {
			if e := a.Ready(ctx); e != nil {
				failure(w, 503, "not ready")
				return
			}
		}
		respond(w, 200, map[string]string{"status": "ready"})
	})
	mux.HandleFunc("GET /openapi.yaml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
		w.Write(a.OpenAPI)
	})
	mux.HandleFunc("POST /api/auth/register", a.register)
	mux.HandleFunc("POST /api/auth/login", a.login)
	app := http.NewServeMux()
	app.HandleFunc("GET /api/budgets", a.budgets)
	app.HandleFunc("POST /api/budgets", a.setBudget)
	app.HandleFunc("GET /api/transactions", a.transactions)
	app.HandleFunc("POST /api/transactions", a.addTransaction)
	app.HandleFunc("GET /api/reports/summary", a.report)
	app.HandleFunc("GET /api/transactions/export.csv", a.exportCSV)
	app.HandleFunc("POST /api/transactions/import.csv", a.importCSV)
	app.HandleFunc("POST /api/transactions/bulk", a.bulk)
	app.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { failure(w, 404, "not found") })
	mux.Handle("/api/", a.authorize(app))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { failure(w, 404, "not found") })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("HTTP panic: %v", rec)
				failure(w, 500, "internal server error")
			}
			log.Printf("HTTP method=%s path=%s duration=%s", r.Method, r.URL.Path, time.Since(start))
		}()
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		timeout := a.Timeout
		if timeout <= 0 {
			timeout = 15 * time.Second
		}
		ctx, c := context.WithTimeout(r.Context(), timeout)
		defer c()
		mux.ServeHTTP(w, r.WithContext(ctx))
	})
}
func (a *API) authorize(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		values := r.Header.Values("Authorization")
		if len(values) != 1 {
			failure(w, 401, "bearer token required")
			return
		}
		parts := strings.Fields(values[0])
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			failure(w, 401, "bearer token required")
			return
		}
		if _, e := a.Tokens.Verify(parts[1]); e != nil {
			failure(w, 401, "invalid or expired token")
			return
		}
		ctx := metadata.AppendToOutgoingContext(r.Context(), "authorization", "Bearer "+parts[1])
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
func respond(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	if e := json.NewEncoder(w).Encode(v); e != nil {
		log.Printf("response encoding: %v", e)
	}
}
func failure(w http.ResponseWriter, code int, msg string) {
	if code == 401 {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	respond(w, code, map[string]string{"error": msg})
}
func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if e := d.Decode(dst); e != nil {
		var max *http.MaxBytesError
		if errors.As(e, &max) {
			failure(w, 413, "request exceeds 2 MiB")
		} else {
			failure(w, 400, "invalid JSON: "+e.Error())
		}
		return false
	}
	if d.Decode(new(any)) != io.EOF {
		failure(w, 400, "request must contain one JSON value")
		return false
	}
	return true
}
func serviceError(w http.ResponseWriter, e error) {
	s := status.Convert(e)
	switch s.Code() {
	case codes.InvalidArgument:
		failure(w, 400, s.Message())
	case codes.Unauthenticated:
		failure(w, 401, s.Message())
	case codes.PermissionDenied:
		failure(w, 403, "access denied")
	case codes.NotFound:
		failure(w, 404, s.Message())
	case codes.AlreadyExists, codes.FailedPrecondition, codes.Aborted:
		failure(w, 409, s.Message())
	case codes.DeadlineExceeded, codes.Canceled:
		failure(w, 504, "request timeout")
	case codes.ResourceExhausted:
		failure(w, 413, "request too large")
	case codes.Unavailable:
		failure(w, 503, "service unavailable")
	default:
		log.Printf("gRPC request failed: %v", e)
		failure(w, 500, "internal server error")
	}
}

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (a *API) register(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if !decode(w, r, &in) {
		return
	}
	u, e := a.Auth.Register(r.Context(), &pb.Credentials{Email: in.Email, Password: in.Password})
	if e != nil {
		serviceError(w, e)
		return
	}
	respond(w, 201, map[string]any{"id": u.Id, "email": u.Email})
}
func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if !decode(w, r, &in) {
		return
	}
	t, e := a.Auth.Login(r.Context(), &pb.Credentials{Email: in.Email, Password: in.Password})
	if e != nil {
		serviceError(w, e)
		return
	}
	respond(w, 200, map[string]any{"access_token": t.AccessToken, "token_type": t.TokenType, "expires_in": t.ExpiresIn})
}
func (a *API) budgets(w http.ResponseWriter, r *http.Request) {
	out, e := a.Ledger.ListBudgets(r.Context(), &pb.Empty{})
	if e != nil {
		serviceError(w, e)
		return
	}
	items := []domain.Budget{}
	for _, b := range out.Items {
		items = append(items, domain.Budget{Category: b.Category, Limit: domain.Money(b.LimitCents)})
	}
	respond(w, 200, items)
}
func (a *API) setBudget(w http.ResponseWriter, r *http.Request) {
	var in domain.Budget
	if !decode(w, r, &in) {
		return
	}
	if e := in.Validate(); e != nil {
		failure(w, 400, e.Error())
		return
	}
	_, e := a.Ledger.SetBudget(r.Context(), &pb.Budget{Category: in.Category, LimitCents: int64(in.Limit)})
	if e != nil {
		serviceError(w, e)
		return
	}
	respond(w, 201, in)
}

type transactionInput struct {
	Amount      domain.Money `json:"amount"`
	Category    string       `json:"category"`
	Description string       `json:"description"`
	Date        string       `json:"date"`
}

func (t transactionInput) domain() domain.Transaction {
	return domain.Transaction{Amount: t.Amount, Category: t.Category, Description: t.Description, Date: t.Date}
}
func fromPB(t *pb.Transaction) domain.Transaction {
	return domain.Transaction{ID: t.Id, Amount: domain.Money(t.AmountCents), Category: t.Category, Description: t.Description, Date: t.Date}
}
func toPB(t domain.Transaction) *pb.Transaction {
	return &pb.Transaction{AmountCents: int64(t.Amount), Category: t.Category, Description: t.Description, Date: t.Date}
}
func (a *API) transactions(w http.ResponseWriter, r *http.Request) {
	out, e := a.Ledger.ListTransactions(r.Context(), &pb.Empty{})
	if e != nil {
		serviceError(w, e)
		return
	}
	items := []domain.Transaction{}
	for _, t := range out.Items {
		items = append(items, fromPB(t))
	}
	respond(w, 200, items)
}
func (a *API) addTransaction(w http.ResponseWriter, r *http.Request) {
	var in transactionInput
	if !decode(w, r, &in) {
		return
	}
	if e := in.domain().Validate(); e != nil {
		failure(w, 400, e.Error())
		return
	}
	out, e := a.Ledger.AddTransaction(r.Context(), toPB(in.domain()))
	if e != nil {
		serviceError(w, e)
		return
	}
	respond(w, 201, fromPB(out))
}
func (a *API) report(w http.ResponseWriter, r *http.Request) {
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if e := domain.Period(from, to); e != nil {
		failure(w, 400, e.Error())
		return
	}
	out, e := a.Ledger.GetReportSummary(r.Context(), &pb.Period{From: from, To: to})
	if e != nil {
		serviceError(w, e)
		return
	}
	report := domain.Report{From: out.From, To: out.To, Total: domain.Money(out.TotalCents), Categories: []domain.CategorySummary{}}
	for _, c := range out.Categories {
		item := domain.CategorySummary{Category: c.Category, Amount: domain.Money(c.AmountCents)}
		if c.HasBudget {
			l := domain.Money(c.LimitCents)
			p := c.UsedPercent
			item.Limit = &l
			item.UsedPercent = &p
		}
		report.Categories = append(report.Categories, item)
	}
	respond(w, 200, report)
}
func (a *API) exportCSV(w http.ResponseWriter, r *http.Request) {
	out, e := a.Ledger.ExportCSV(r.Context(), &pb.Empty{})
	if e != nil {
		serviceError(w, e)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="transactions.csv"`)
	w.WriteHeader(200)
	w.Write(out.Data)
}
func workers(w http.ResponseWriter, r *http.Request) (int, bool) {
	value := r.URL.Query().Get("workers")
	if value == "" {
		return 4, true
	}
	n, e := strconv.Atoi(value)
	if e != nil || n < 1 || n > 32 {
		failure(w, 400, "workers must be between 1 and 32")
		return 0, false
	}
	return n, true
}
func result(out *pb.ImportResult) domain.ImportResult {
	r := domain.ImportResult{Accepted: int(out.Accepted), Rejected: int(out.Rejected), Unprocessed: int(out.Unprocessed), Errors: []domain.RowError{}}
	for _, e := range out.Errors {
		r.Errors = append(r.Errors, domain.RowError{Index: int(e.Index), Error: e.Error})
	}
	return r
}
func (a *API) importCSV(w http.ResponseWriter, r *http.Request) {
	n, ok := workers(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 5<<20)
	b, e := io.ReadAll(r.Body)
	if e != nil {
		var max *http.MaxBytesError
		if errors.As(e, &max) {
			failure(w, 413, "CSV exceeds 5 MiB")
		} else {
			failure(w, 400, "cannot read CSV")
		}
		return
	}
	out, e := a.Ledger.ImportCSV(r.Context(), &pb.CSVFile{Data: b, Workers: int32(n)})
	if e != nil {
		serviceError(w, e)
		return
	}
	respond(w, 200, result(out))
}
func (a *API) bulk(w http.ResponseWriter, r *http.Request) {
	n, ok := workers(w, r)
	if !ok {
		return
	}
	var input []transactionInput
	if !decode(w, r, &input) {
		return
	}
	if input == nil || len(input) > 10000 {
		failure(w, 400, "provide a JSON array with at most 10000 rows")
		return
	}
	items := make([]*pb.Transaction, 0, len(input))
	for _, t := range input {
		items = append(items, toPB(t.domain()))
	}
	out, e := a.Ledger.BulkImport(r.Context(), &pb.BulkRequest{Items: items, Workers: int32(n)})
	if e != nil {
		serviceError(w, e)
		return
	}
	respond(w, 200, result(out))
}
