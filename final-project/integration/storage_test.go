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
	"errors"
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
	c := cache.New(address, "", 0, ledger.DefaultCacheTimeout)
	if e = c.Client.Ping(ctx).Err(); e != nil {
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
	version, e := ledgerpg.New(db).Version(ctx, user.ID)
	if e != nil {
		t.Fatal(e)
	}
	reportKey := fmt.Sprintf("user:%d:report:summary:2026-12-01:2026-12-31:dbv%d", user.ID, version)
	if ttl := c.Client.TTL(ctx, reportKey).Val(); ttl <= 0 || ttl > 30*time.Second {
		t.Fatal("report TTL", ttl)
	}
	if _, e = s.ListBudgets(ctx); e != nil {
		t.Fatal(e)
	}
	budgetKey := fmt.Sprintf("user:%d:budgets:all:dbv%d", user.ID, version)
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
	version, e = repo.Version(ctx, user.ID)
	if e != nil || version != 22 { // Two budget writes and twenty accepted transactions.
		t.Fatal("durable version", version, e)
	}
	if _, e = s.AddTransaction(ctx, items[0]); !errors.Is(e, domain.ErrBudgetExceeded) {
		t.Fatal("expected rejected transaction", e)
	}
	if got, err := repo.Version(ctx, user.ID); err != nil || got != version {
		t.Fatal("rejected write changed version", got, err)
	}
	// Keep valid old entries alive while Redis stops answering commands.
	if _, e = s.Report(ctx, "2026-12-01", "2026-12-31"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.ListBudgets(ctx); e != nil {
		t.Fatal(e)
	}
	if e = c.Client.Do(ctx, "CLIENT", "PAUSE", 750, "ALL").Err(); e != nil {
		t.Fatal(e)
	}
	if e = s.SetBudget(ctx, domain.Budget{Category: "food", Limit: 3000}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.AddTransaction(ctx, items[0]); e != nil {
		t.Fatal(e)
	}
	start := time.Now()
	report, e = s.Report(ctx, "2026-12-01", "2026-12-31")
	if e != nil || report.Total != 2100 || time.Since(start) > 500*time.Millisecond {
		t.Fatal("hung Redis did not fall back within budget", report, e, time.Since(start))
	}
	// Wait for the pause to end; the same client must recover without a restart.
	waitCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	for c.Client.Ping(waitCtx).Err() != nil {
		if waitCtx.Err() != nil {
			t.Fatal("Redis did not recover")
		}
	}
	report, e = s.Report(ctx, "2026-12-01", "2026-12-31")
	if e != nil || report.Total != 2100 {
		t.Fatal("stale report after recovery", report, e)
	}
	budgets, e = s.ListBudgets(ctx)
	if e != nil || budgets[0].Limit != 3000 {
		t.Fatal("stale budgets after recovery", budgets, e)
	}
	// A failed version update must roll back the data write as well.
	if _, e = db.ExecContext(ctx, "UPDATE user_cache_versions SET version=9223372036854775807 WHERE user_id=$1", user.ID); e != nil {
		t.Fatal(e)
	}
	if e = repo.SetBudget(ctx, user.ID, domain.Budget{Category: "rollback", Limit: 1000}); e == nil {
		t.Fatal("expected version overflow")
	}
	if _, e = repo.AddTransaction(ctx, user.ID, domain.Transaction{Amount: 100, Category: "rollback", Date: "2026-12-13"}); e == nil {
		t.Fatal("expected version overflow")
	}
	var count int
	if e = db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM budgets WHERE user_id=$1 AND category='rollback') +
		(SELECT COUNT(*) FROM transactions WHERE user_id=$1 AND category='rollback')`, user.ID).Scan(&count); e != nil || count != 0 {
		t.Fatal("write committed without its version", count, e)
	}
	keys, _ := c.Client.Keys(ctx, fmt.Sprintf("user:%d:*", user.ID)).Result()
	if len(keys) > 0 {
		c.Client.Del(ctx, keys...)
	}
}
