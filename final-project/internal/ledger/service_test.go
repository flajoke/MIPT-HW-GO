package ledger

import (
	"cashcraft/internal/domain"
	"cashcraft/internal/identity"
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type memoryRepo struct {
	mu           sync.Mutex
	budgets      map[int64]map[string]domain.Budget
	tx           map[int64][]domain.Transaction
	next         int64
	reads        int
	delay        time.Duration
	active, peak atomic.Int64
}

func newRepo() *memoryRepo {
	return &memoryRepo{budgets: map[int64]map[string]domain.Budget{}, tx: map[int64][]domain.Transaction{}}
}
func (r *memoryRepo) SetBudget(_ context.Context, u int64, b domain.Budget) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.budgets[u] == nil {
		r.budgets[u] = map[string]domain.Budget{}
	}
	r.budgets[u][b.Category] = b
	return nil
}
func (r *memoryRepo) ListBudgets(_ context.Context, u int64) ([]domain.Budget, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reads++
	out := []domain.Budget{}
	for _, b := range r.budgets[u] {
		out = append(out, b)
	}
	return out, nil
}
func (r *memoryRepo) AddTransaction(ctx context.Context, u int64, v domain.Transaction) (domain.Transaction, error) {
	active := r.active.Add(1)
	defer r.active.Add(-1)
	for {
		old := r.peak.Load()
		if active <= old || r.peak.CompareAndSwap(old, active) {
			break
		}
	}
	if r.delay > 0 {
		select {
		case <-ctx.Done():
			return v, ctx.Err()
		case <-time.After(r.delay):
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if e := ctx.Err(); e != nil {
		return v, e
	}
	var spent domain.Money
	for _, t := range r.tx[u] {
		if t.Category == v.Category {
			spent += t.Amount
		}
	}
	if b, ok := r.budgets[u][v.Category]; ok && !domain.Allowed(spent, v.Amount, b.Limit) {
		return v, domain.ErrBudgetExceeded
	}
	r.next++
	v.ID = r.next
	r.tx[u] = append(r.tx[u], v)
	return v, nil
}
func (r *memoryRepo) ListTransactions(_ context.Context, u int64) ([]domain.Transaction, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]domain.Transaction{}, r.tx[u]...), nil
}
func (r *memoryRepo) Summary(_ context.Context, u int64, f, to string) (domain.Report, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reads++
	report := domain.Report{From: f, To: to, Categories: []domain.CategorySummary{}}
	amounts := map[string]domain.Money{}
	for _, t := range r.tx[u] {
		if t.Date >= f && t.Date <= to {
			amounts[t.Category] += t.Amount
			report.Total += t.Amount
		}
	}
	for _, b := range r.budgets[u] {
		amounts[b.Category] += 0
	}
	for c, a := range amounts {
		v := domain.CategorySummary{Category: c, Amount: a}
		if b, ok := r.budgets[u][c]; ok {
			limit := b.Limit
			p := float64(a) * 100 / float64(limit)
			v.Limit = &limit
			v.UsedPercent = &p
		}
		report.Categories = append(report.Categories, v)
	}
	sort.Slice(report.Categories, func(i, j int) bool { return report.Categories[i].Category < report.Categories[j].Category })
	return report, nil
}

type cacheValue struct {
	b       []byte
	expires time.Time
}
type memoryCache struct {
	mu       sync.Mutex
	values   map[string]cacheValue
	versions map[int64]int64
	now      time.Time
	fail     bool
}

func newCache() *memoryCache {
	return &memoryCache{values: map[string]cacheValue{}, versions: map[int64]int64{}, now: time.Now()}
}
func (c *memoryCache) Get(_ context.Context, k string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.values[k]
	if c.fail || !ok || !c.now.Before(v.expires) {
		return nil, fmt.Errorf("miss")
	}
	return append([]byte{}, v.b...), nil
}
func (c *memoryCache) Set(_ context.Context, k string, b []byte, ttl time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.values[k] = cacheValue{append([]byte{}, b...), c.now.Add(ttl)}
	return nil
}
func (c *memoryCache) Version(_ context.Context, u int64) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fail {
		return 0, fmt.Errorf("offline")
	}
	return c.versions[u], nil
}
func (c *memoryCache) Bump(_ context.Context, u int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.versions[u]++
	return nil
}
func tx(amount domain.Money) domain.Transaction {
	return domain.Transaction{Amount: amount, Category: "food", Date: "2026-12-13"}
}
func TestCacheIsolationAndInvalidation(t *testing.T) {
	r, c := newRepo(), newCache()
	s := New(r, c, 30*time.Second, 20*time.Second)
	a, b := identity.WithUser(context.Background(), 1), identity.WithUser(context.Background(), 2)
	if e := s.SetBudget(a, domain.Budget{Category: "food", Limit: 10000}); e != nil {
		t.Fatal(e)
	}
	if _, e := s.AddTransaction(a, tx(100)); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		report, e := s.Report(a, "2026-12-01", "2026-12-31")
		if e != nil || report.Total != 100 {
			t.Fatal(report, e)
		}
	}
	if r.reads != 1 {
		t.Fatal("report not cached", r.reads)
	}
	other, e := s.Report(b, "2026-12-01", "2026-12-31")
	if e != nil || other.Total != 0 {
		t.Fatal("cross-user data leak", other, e)
	}
	s.ListBudgets(a)
	s.ListBudgets(a)
	if r.reads != 3 {
		t.Fatal("budget not cached", r.reads)
	}
	if e = s.SetBudget(a, domain.Budget{Category: "food", Limit: 20000}); e != nil {
		t.Fatal(e)
	}
	budgets, e := s.ListBudgets(a)
	if e != nil || budgets[0].Limit != 20000 {
		t.Fatal("stale budget", budgets, e)
	}
	if _, e = s.AddTransaction(a, tx(200)); e != nil {
		t.Fatal(e)
	}
	report, e := s.Report(a, "2026-12-01", "2026-12-31")
	if e != nil || report.Total != 300 {
		t.Fatal("stale report", report, e)
	}
	previous := r.reads
	c.now = c.now.Add(time.Minute)
	s.Report(a, "2026-12-01", "2026-12-31")
	if r.reads != previous+1 {
		t.Fatal("expired cache served")
	}
	c.fail = true
	if _, e = s.Report(a, "2026-12-01", "2026-12-31"); e != nil {
		t.Fatal("Redis failure did not fall back", e)
	}
	if _, e = s.ListBudgets(context.Background()); !errors.Is(e, domain.ErrUnauthorized) {
		t.Fatal(e)
	}
}
func TestBulkNoOverspendAndWorkerBound(t *testing.T) {
	r := newRepo()
	r.delay = time.Millisecond
	s := New(r, nil, time.Second, time.Second)
	ctx := identity.WithUser(context.Background(), 1)
	if e := s.SetBudget(ctx, domain.Budget{Category: "food", Limit: 1000}); e != nil {
		t.Fatal(e)
	}
	items := make([]domain.Transaction, 100)
	for i := range items {
		items[i] = tx(100)
	}
	out, e := s.Bulk(ctx, items, 8)
	if e != nil || out.Accepted != 10 || out.Rejected != 90 || out.Unprocessed != 0 {
		t.Fatal(out, e)
	}
	if r.peak.Load() > 8 || r.peak.Load() < 2 {
		t.Fatal("worker pool bound", r.peak.Load())
	}
	saved, _ := s.ListTransactions(ctx)
	if len(saved) != 10 {
		t.Fatal(len(saved))
	}
}
func TestBulkCancellation(t *testing.T) {
	r := newRepo()
	r.delay = time.Second
	s := New(r, nil, time.Second, time.Second)
	ctx, cancel := context.WithCancel(identity.WithUser(context.Background(), 1))
	items := make([]domain.Transaction, 100)
	for i := range items {
		items[i] = tx(100)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		out, e := s.Bulk(ctx, items, 4)
		if !errors.Is(e, context.Canceled) || out.Accepted+out.Rejected+out.Unprocessed != 100 {
			t.Errorf("result %+v %v", out, e)
		}
	}()
	for r.active.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("pool did not stop")
	}
	if r.active.Load() != 0 {
		t.Fatal("worker leaked")
	}
}
func TestCSVValidationAndExport(t *testing.T) {
	r := newRepo()
	s := New(r, nil, time.Second, time.Second)
	ctx := identity.WithUser(context.Background(), 1)
	csv := "\ufeffamount,category,description,date\n12.30,еда,Обед,2026-12-13\n0,food,bad,2026-12-13\nabc,food,bad,2026-12-13\n1,food,bad,2026-02-30\n"
	out, e := s.ImportCSV(ctx, []byte(csv), 2)
	if e != nil || out.Accepted != 1 || out.Rejected != 3 {
		t.Fatal(out, e)
	}
	if out.Errors[0].Index != 3 || out.Errors[1].Index != 4 {
		t.Fatal(out.Errors)
	}
	if _, e = s.ImportCSV(ctx, []byte("wrong,header\n"), 2); !errors.Is(e, domain.ErrValidation) {
		t.Fatal(e)
	}
	if _, e = s.Bulk(ctx, nil, 0); !errors.Is(e, domain.ErrValidation) {
		t.Fatal(e)
	}
	v := tx(1)
	v.Description = "=IMPORTXML(\"evil\")"
	s.AddTransaction(ctx, v)
	export, e := s.ExportCSV(ctx)
	if e != nil || !strings.Contains(string(export), "12.30") || !strings.Contains(string(export), "'=IMPORTXML") {
		t.Fatal(string(export), e)
	}
	out, e = s.ImportCSV(ctx, []byte("amount;category;description;date\n1.50;food;test;2026-12-13\n"), 1)
	if e != nil || out.Accepted != 1 {
		t.Fatal(out, e)
	}
}
