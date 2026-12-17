package ledger

import (
	"cashcraft/internal/domain"
	"cashcraft/internal/identity"
	"context"
	"errors"
	"testing"
	"time"
)

type cacheFuncs struct {
	get func(context.Context, string) ([]byte, error)
	set func(context.Context, string, []byte, time.Duration) error
}

func (c cacheFuncs) Get(ctx context.Context, key string) ([]byte, error) { return c.get(ctx, key) }
func (c cacheFuncs) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return c.set(ctx, key, value, ttl)
}

type reportRepo struct {
	Repository
	load func(context.Context) (domain.Report, error)
}

func (r reportRepo) Summary(ctx context.Context, _ int64, _, _ string) (domain.Report, error) {
	return r.load(ctx)
}

func TestCacheReadTimeoutFallsBack(t *testing.T) {
	for _, kind := range []string{"report", "budgets"} {
		t.Run(kind, func(t *testing.T) {
			r := newRepo()
			sets := 0
			c := cacheFuncs{
				get: func(ctx context.Context, _ string) ([]byte, error) {
					<-ctx.Done()
					return nil, ctx.Err()
				},
				set: func(context.Context, string, []byte, time.Duration) error { sets++; return nil },
			}
			s := New(r, c, time.Minute, time.Minute, Options{CacheTimeout: 20 * time.Millisecond})
			ctx := identity.WithUser(context.Background(), 1)
			var err error
			if kind == "report" {
				_, err = s.Report(ctx, "2026-12-01", "2026-12-31")
			} else {
				_, err = s.ListBudgets(ctx)
			}
			if err != nil || r.reads != 1 || sets != 0 || ctx.Err() != nil {
				t.Fatalf("fallback: err=%v reads=%d sets=%d parent=%v", err, r.reads, sets, ctx.Err())
			}
		})
	}
}

func TestCacheGetAndSetShareDeadline(t *testing.T) {
	ctx := identity.WithUser(context.Background(), 1)
	var deadline time.Time
	sets := 0
	c := cacheFuncs{
		get: func(ctx context.Context, _ string) ([]byte, error) {
			deadline, _ = ctx.Deadline()
			time.Sleep(10 * time.Millisecond)
			return nil, ErrCacheMiss
		},
		set: func(ctx context.Context, _ string, _ []byte, _ time.Duration) error {
			sets++
			if got, ok := ctx.Deadline(); !ok || !got.Equal(deadline) {
				t.Errorf("Set received a new cache budget: %v != %v", got, deadline)
			}
			<-ctx.Done()
			return ctx.Err()
		},
	}
	s := New(newRepo(), c, time.Minute, time.Minute, Options{CacheTimeout: 50 * time.Millisecond})
	if _, err := s.Report(ctx, "2026-12-01", "2026-12-31"); err != nil || sets != 1 {
		t.Fatalf("write timeout reached client: %v; sets=%d", err, sets)
	}
}

func TestDatabaseKeepsCallerContext(t *testing.T) {
	ctx := identity.WithUser(context.Background(), 1)
	for _, readTimeout := range []bool{false, true} {
		t.Run(map[bool]string{false: "slow database", true: "timed out cache"}[readTimeout], func(t *testing.T) {
			r := reportRepo{Repository: newRepo(), load: func(dbCtx context.Context) (domain.Report, error) {
				if dbCtx != ctx {
					t.Error("database received cache context")
				}
				time.Sleep(30 * time.Millisecond)
				return domain.Report{Total: 123}, dbCtx.Err()
			}}
			c := cacheFuncs{
				get: func(ctx context.Context, _ string) ([]byte, error) {
					if readTimeout {
						<-ctx.Done()
						return nil, ctx.Err()
					}
					return nil, ErrCacheMiss
				},
				set: func(context.Context, string, []byte, time.Duration) error {
					t.Error("write attempted after cache budget expired")
					return nil
				},
			}
			s := New(r, c, time.Minute, time.Minute, Options{CacheTimeout: 10 * time.Millisecond})
			if report, err := s.Report(ctx, "2026-12-01", "2026-12-31"); err != nil || report.Total != 123 {
				t.Fatal(report, err)
			}
		})
	}
}

func TestCacheHonorsCallerCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(identity.WithUser(context.Background(), 1))
	r := newRepo()
	c := cacheFuncs{get: func(ctx context.Context, _ string) ([]byte, error) {
		cancel()
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	s := New(r, c, time.Minute, time.Minute)
	_, err := s.Report(ctx, "2026-12-01", "2026-12-31")
	if !errors.Is(err, context.Canceled) {
		t.Fatal("caller cancellation lost", err)
	}
}

func TestCacheRecoveryDoesNotResurrectOldVersion(t *testing.T) {
	r, c := newRepo(), newCache()
	s := New(r, c, time.Minute, time.Minute)
	ctx := identity.WithUser(context.Background(), 1)
	s.SetBudget(ctx, domain.Budget{Category: "food", Limit: 1000})
	s.AddTransaction(ctx, tx(100))
	if _, err := s.Report(ctx, "2026-12-01", "2026-12-31"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ListBudgets(ctx); err != nil {
		t.Fatal(err)
	}
	c.fail = true
	if _, err := s.AddTransaction(ctx, tx(200)); err != nil {
		t.Fatal(err)
	}
	if err := s.SetBudget(ctx, domain.Budget{Category: "food", Limit: 2000}); err != nil {
		t.Fatal(err)
	}
	if report, err := s.Report(ctx, "2026-12-01", "2026-12-31"); err != nil || report.Total != 300 {
		t.Fatal(report, err)
	}
	c.fail = false // Old keys still exist with unexpired TTLs.
	if report, err := s.Report(ctx, "2026-12-01", "2026-12-31"); err != nil || report.Total != 300 {
		t.Fatal("stale report after recovery", report, err)
	}
	if budgets, err := s.ListBudgets(ctx); err != nil || budgets[0].Limit != 2000 {
		t.Fatal("stale budgets after recovery", budgets, err)
	}
	reads := r.reads
	s.Report(ctx, "2026-12-01", "2026-12-31")
	s.ListBudgets(ctx)
	if r.reads != reads {
		t.Fatal("cache did not recover")
	}
}

func TestConcurrentWriteCannotPoisonNewVersion(t *testing.T) {
	r, c := newRepo(), newCache()
	ctx := identity.WithUser(context.Background(), 1)
	r.AddTransaction(ctx, 1, tx(100))
	wrapped := reportRepo{Repository: r, load: func(ctx context.Context) (domain.Report, error) {
		old, err := r.Summary(ctx, 1, "2026-12-01", "2026-12-31")
		r.AddTransaction(ctx, 1, tx(200)) // Commit after the report snapshot, before cache Set.
		return old, err
	}}
	s := New(wrapped, c, time.Minute, time.Minute)
	if report, err := s.Report(ctx, "2026-12-01", "2026-12-31"); err != nil || report.Total != 100 {
		t.Fatal(report, err)
	}
	s.repo = r
	if report, err := s.Report(ctx, "2026-12-01", "2026-12-31"); err != nil || report.Total != 300 {
		t.Fatal("old snapshot cached under new version", report, err)
	}
}
