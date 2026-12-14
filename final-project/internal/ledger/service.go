package ledger

import (
	"cashcraft/internal/domain"
	"cashcraft/internal/identity"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"
)

type Service struct {
	repo                 Repository
	cache                Cache
	reportTTL, budgetTTL time.Duration
}

func New(repo Repository, c Cache, reportTTL, budgetTTL time.Duration) *Service {
	return &Service{repo, c, reportTTL, budgetTTL}
}
func user(ctx context.Context) (int64, error) {
	id := identity.User(ctx)
	if id <= 0 {
		return 0, domain.ErrUnauthorized
	}
	return id, nil
}
func (s *Service) invalidate(ctx context.Context, id int64) {
	if s.cache != nil {
		if e := s.cache.Bump(ctx, id); e != nil {
			log.Printf("cache invalidation failed user=%d: %v", id, e)
		}
	}
}
func (s *Service) SetBudget(ctx context.Context, b domain.Budget) error {
	id, e := user(ctx)
	if e != nil {
		return e
	}
	if e = b.Validate(); e != nil {
		return e
	}
	if e = s.repo.SetBudget(ctx, id, b); e != nil {
		return e
	}
	s.invalidate(ctx, id)
	return nil
}
func (s *Service) AddTransaction(ctx context.Context, t domain.Transaction) (domain.Transaction, error) {
	id, e := user(ctx)
	if e != nil {
		return t, e
	}
	if e = t.Validate(); e != nil {
		return t, e
	}
	t, e = s.repo.AddTransaction(ctx, id, t)
	if e == nil {
		s.invalidate(ctx, id)
	}
	return t, e
}
func (s *Service) ListTransactions(ctx context.Context) ([]domain.Transaction, error) {
	id, e := user(ctx)
	if e != nil {
		return nil, e
	}
	return s.repo.ListTransactions(ctx, id)
}
func (s *Service) key(ctx context.Context, id int64, kind string) string {
	if s.cache == nil {
		return ""
	}
	v, e := s.cache.Version(ctx, id)
	if e != nil {
		log.Printf("cache unavailable user=%d: %v", id, e)
		return ""
	}
	return fmt.Sprintf("user:%d:%s:v%d", id, kind, v)
}
func (s *Service) read(ctx context.Context, key string, out any) bool {
	if key == "" {
		return false
	}
	b, e := s.cache.Get(ctx, key)
	return e == nil && json.Unmarshal(b, out) == nil
}
func (s *Service) write(ctx context.Context, key string, value any, ttl time.Duration) {
	if key == "" {
		return
	}
	b, e := json.Marshal(value)
	if e == nil {
		if e = s.cache.Set(ctx, key, b, ttl); e != nil {
			log.Printf("cache set failed: %v", e)
		}
	}
}
func (s *Service) ListBudgets(ctx context.Context) ([]domain.Budget, error) {
	id, e := user(ctx)
	if e != nil {
		return nil, e
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	key := s.key(ctx, id, "budgets:all")
	var out []domain.Budget
	if s.read(ctx, key, &out) {
		log.Printf("budgets cache hit user=%d key=%s", id, key)
		return out, ctx.Err()
	}
	log.Printf("budgets cache miss user=%d", id)
	out, e = s.repo.ListBudgets(ctx, id)
	if e == nil {
		s.write(ctx, key, out, s.budgetTTL)
	}
	return out, e
}
func (s *Service) Report(ctx context.Context, from, to string) (domain.Report, error) {
	id, e := user(ctx)
	if e != nil {
		return domain.Report{}, e
	}
	if e = domain.Period(from, to); e != nil {
		return domain.Report{}, e
	}
	if e = ctx.Err(); e != nil {
		return domain.Report{}, e
	}
	key := s.key(ctx, id, "report:summary:"+from+":"+to)
	var out domain.Report
	if s.read(ctx, key, &out) {
		log.Printf("report cache hit user=%d key=%s", id, key)
		return out, ctx.Err()
	}
	log.Printf("report cache miss user=%d period=%s..%s", id, from, to)
	out, e = s.repo.Summary(ctx, id, from, to)
	if e == nil {
		s.write(ctx, key, out, s.reportTTL)
	}
	return out, e
}
