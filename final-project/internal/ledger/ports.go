package ledger

import (
	"cashcraft/internal/domain"
	"context"
	"time"
)

type Repository interface {
	SetBudget(context.Context, int64, domain.Budget) error
	ListBudgets(context.Context, int64) ([]domain.Budget, error)
	AddTransaction(context.Context, int64, domain.Transaction) (domain.Transaction, error)
	ListTransactions(context.Context, int64) ([]domain.Transaction, error)
	Summary(context.Context, int64, string, string) (domain.Report, error)
}
type Cache interface {
	Get(context.Context, string) ([]byte, error)
	Set(context.Context, string, []byte, time.Duration) error
	Version(context.Context, int64) (int64, error)
	Bump(context.Context, int64) error
}
