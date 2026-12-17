package ledger

import (
	"cashcraft/internal/domain"
	"cashcraft/internal/identity"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"
)

type Service struct {
	repo                 Repository
	cache                Cache
	reportTTL, budgetTTL time.Duration
	cacheTimeout         time.Duration
	observer             CacheObserver
}

const DefaultCacheTimeout = 150 * time.Millisecond

type Options struct {
	CacheTimeout time.Duration
	Observer     CacheObserver
}

func New(repo Repository, c Cache, reportTTL, budgetTTL time.Duration, options ...Options) *Service {
	s := &Service{repo: repo, cache: c, reportTTL: reportTTL, budgetTTL: budgetTTL, cacheTimeout: DefaultCacheTimeout}
	if len(options) > 0 {
		if options[0].CacheTimeout > 0 {
			s.cacheTimeout = options[0].CacheTimeout
		}
		s.observer = options[0].Observer
	}
	return s
}
func user(ctx context.Context) (int64, error) {
	id := identity.User(ctx)
	if id <= 0 {
		return 0, domain.ErrUnauthorized
	}
	return id, nil
}
func (s *Service) SetBudget(ctx context.Context, b domain.Budget) error {
	id, e := user(ctx)
	if e != nil {
		return e
	}
	if e = b.Validate(); e != nil {
		return e
	}
	return s.repo.SetBudget(ctx, id, b)
}
func (s *Service) AddTransaction(ctx context.Context, t domain.Transaction) (domain.Transaction, error) {
	id, e := user(ctx)
	if e != nil {
		return t, e
	}
	if e = t.Validate(); e != nil {
		return t, e
	}
	return s.repo.AddTransaction(ctx, id, t)
}
func (s *Service) ListTransactions(ctx context.Context) ([]domain.Transaction, error) {
	id, e := user(ctx)
	if e != nil {
		return nil, e
	}
	return s.repo.ListTransactions(ctx, id)
}
func (s *Service) lookup(kind, result string) {
	if s.observer != nil {
		s.observer.Lookup(kind, result)
	}
}

func (s *Service) operation(kind, operation string, start time.Time, failed bool) {
	if s.observer != nil {
		s.observer.Operation(kind, operation, time.Since(start), failed)
	}
}

func cached[T any](ctx context.Context, s *Service, id int64, kind, suffix string, ttl time.Duration, load func(context.Context) (T, error)) (T, error) {
	var out T
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if s.cache == nil {
		s.lookup(kind, "bypass")
		return load(ctx)
	}
	// Read the durable version before calculating data. A concurrent write can
	// only leave an unused old-version key, never poison the new version.
	version, err := s.repo.Version(ctx, id)
	if err != nil {
		return out, err
	}
	key := fmt.Sprintf("user:%d:%s:dbv%d", id, suffix, version)
	// Get and Set share this deadline. Database work keeps the caller's context.
	cacheCtx, cancel := context.WithTimeout(ctx, s.cacheTimeout)
	defer cancel()
	start := time.Now()
	data, err := s.cache.Get(cacheCtx, key)
	s.operation(kind, "get", start, err != nil && !errors.Is(err, ErrCacheMiss))
	canWrite := err == nil || errors.Is(err, ErrCacheMiss)
	result := "miss"
	if err == nil {
		start = time.Now()
		err = json.Unmarshal(data, &out)
		s.operation(kind, "decode", start, err != nil)
		if err == nil {
			s.lookup(kind, "hit")
			log.Printf("%s cache hit user=%d key=%s", kind, id, key)
			return out, ctx.Err()
		}
	}
	if err != nil && !errors.Is(err, ErrCacheMiss) {
		result = "error"
		log.Printf("%s cache unavailable user=%d: %v", kind, id, err)
	} else {
		log.Printf("%s cache miss user=%d key=%s", kind, id, key)
	}
	s.lookup(kind, result)
	out, err = load(ctx)
	if err != nil {
		return out, err
	}
	// Do not try another Redis operation after a failed read or spent budget.
	if canWrite && cacheCtx.Err() == nil {
		start = time.Now()
		data, err = json.Marshal(out)
		s.operation(kind, "encode", start, err != nil)
		if err == nil && cacheCtx.Err() == nil {
			start = time.Now()
			err = s.cache.Set(cacheCtx, key, data, ttl)
			s.operation(kind, "set", start, err != nil)
			if err != nil {
				log.Printf("%s cache set failed user=%d: %v", kind, id, err)
			}
		}
	}
	return out, ctx.Err()
}
func (s *Service) ListBudgets(ctx context.Context) ([]domain.Budget, error) {
	id, e := user(ctx)
	if e != nil {
		return nil, e
	}
	return cached(ctx, s, id, "budgets", "budgets:all", s.budgetTTL, func(ctx context.Context) ([]domain.Budget, error) {
		return s.repo.ListBudgets(ctx, id)
	})
}
func (s *Service) Report(ctx context.Context, from, to string) (domain.Report, error) {
	id, e := user(ctx)
	if e != nil {
		return domain.Report{}, e
	}
	if e = domain.Period(from, to); e != nil {
		return domain.Report{}, e
	}
	return cached(ctx, s, id, "report", "report:summary:"+from+":"+to, s.reportTTL, func(ctx context.Context) (domain.Report, error) {
		return s.repo.Summary(ctx, id, from, to)
	})
}
