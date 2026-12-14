//go:build integration

package integration

import (
	authpg "cashcraft/internal/auth/repository/pg"
	"cashcraft/internal/cache"
	"cashcraft/internal/domain"
	"cashcraft/internal/identity"
	"cashcraft/internal/ledger"
	ledgerpg "cashcraft/internal/ledger/repository/pg"
	"cashcraft/internal/storage"
	"cashcraft/migrations"
	"context"
	"fmt"
	"github.com/pressly/goose/v3"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPostgresRedis(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL for an isolated test database")
	}
	ctx := context.Background()
	db, e := storage.Open(ctx, dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	goose.SetBaseFS(migrations.FS)
	if e = goose.SetDialect("postgres"); e != nil {
		t.Fatal(e)
	}
	if e = goose.UpContext(ctx, db, "."); e != nil {
		t.Fatal(e)
	}
	user, e := authpg.New(db).Create(ctx, fmt.Sprintf("integration-%d@example.test", time.Now().UnixNano()), "test-hash")
	if e != nil {
		t.Fatal(e)
	}
	defer func() {
		db.Exec("DELETE FROM transactions WHERE user_id=$1", user.ID)
		db.Exec("DELETE FROM budgets WHERE user_id=$1", user.ID)
		db.Exec("DELETE FROM users WHERE id=$1", user.ID)
	}()
	address := os.Getenv("TEST_REDIS_ADDR")
	if address == "" {
		address = "localhost:6379"
	}
	c, e := cache.Open(ctx, address, "", 0)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Client.Close()
	s := ledger.New(ledgerpg.New(db), c, 30*time.Second, 20*time.Second)
	ctx = identity.WithUser(ctx, user.ID)
	if e = s.SetBudget(ctx, domain.Budget{Category: "food", Limit: 1000}); e != nil {
		t.Fatal(e)
	}
	items := make([]domain.Transaction, 100)
	for i := range items {
		items[i] = domain.Transaction{Amount: 100, Category: "food", Date: "2026-12-13"}
	}
	out, e := s.Bulk(ctx, items, 16)
	if e != nil || out.Accepted != 10 || out.Rejected != 90 {
		t.Fatal(out, e)
	}
	report, e := s.Report(ctx, "2026-12-01", "2026-12-31")
	if e != nil || report.Total != 1000 || *report.Categories[0].UsedPercent != 100 {
		t.Fatal(report, e)
	}
	if _, e = s.Report(ctx, "2026-12-01", "2026-12-31"); e != nil {
		t.Fatal(e)
	}
	version, e := c.Version(ctx, user.ID)
	if e != nil {
		t.Fatal(e)
	}
	reportKey := fmt.Sprintf("user:%d:report:summary:2026-12-01:2026-12-31:v%d", user.ID, version)
	if ttl := c.Client.TTL(ctx, reportKey).Val(); ttl <= 0 || ttl > 30*time.Second {
		t.Fatal("report TTL", ttl)
	}
	if _, e = s.ListBudgets(ctx); e != nil {
		t.Fatal(e)
	}
	budgetKey := fmt.Sprintf("user:%d:budgets:all:v%d", user.ID, version)
	if ttl := c.Client.TTL(ctx, budgetKey).Val(); ttl <= 0 || ttl > 20*time.Second {
		t.Fatal("budget TTL", ttl)
	}
	// A corrupt cache entry is never returned as a report.
	c.Client.Set(ctx, reportKey, "broken-json", time.Minute)
	report, e = s.Report(ctx, "2026-12-01", "2026-12-31")
	if e != nil || report.Total != 1000 {
		t.Fatal(report, e)
	}
	if e = s.SetBudget(ctx, domain.Budget{Category: "food", Limit: 2000}); e != nil {
		t.Fatal(e)
	}
	budgets, e := s.ListBudgets(ctx)
	if e != nil || budgets[0].Limit != 2000 {
		t.Fatal("stale budget", budgets, e)
	}
	// Direct concurrent repository calls must enforce the same atomic budget rule.
	var accepted atomic.Int64
	var wg sync.WaitGroup
	repo := ledgerpg.New(db)
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, e := repo.AddTransaction(ctx, user.ID, domain.Transaction{Amount: 100, Category: "food", Date: "2026-12-13"})
			if e == nil {
				accepted.Add(1)
			}
		}()
	}
	wg.Wait()
	if accepted.Load() != 10 {
		t.Fatal("concurrent overspend", accepted.Load())
	}
	reopened, e := storage.Open(ctx, dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer reopened.Close()
	saved, e := ledgerpg.New(reopened).ListTransactions(ctx, user.ID)
	if e != nil || len(saved) != 20 {
		t.Fatal("persistence", len(saved), e)
	}
	// Another user cannot read this user's rows or budgets.
	other := identity.WithUser(context.Background(), user.ID+100000000)
	rows, e := s.ListTransactions(other)
	if e != nil || len(rows) != 0 {
		t.Fatal("cross-user transaction leak", rows, e)
	}
	keys, _ := c.Client.Keys(ctx, fmt.Sprintf("user:%d:*", user.ID)).Result()
	if len(keys) > 0 {
		c.Client.Del(ctx, keys...)
	}
}
