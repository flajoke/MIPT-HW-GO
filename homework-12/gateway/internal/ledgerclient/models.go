// Package ledgerclient adapts local protobuf messages to HTTP-facing data.
// It has no dependency on the Ledger module or its domain/storage packages.
package ledgerclient

import (
	"context"
	"errors"
)

type Transaction struct {
	ID                          int
	Amount                      float64
	Category, Description, Date string
}
type Budget struct {
	Category string  `json:"category"`
	Limit    float64 `json:"limit"`
}
type CategorySummary struct {
	Category string  `json:"category"`
	Amount   float64 `json:"amount"`
}
type ReportSummary struct {
	From       string            `json:"from"`
	To         string            `json:"to"`
	Total      float64           `json:"total"`
	Categories []CategorySummary `json:"categories"`
}
type BulkError struct {
	Index int
	Error string
}
type BulkResult struct {
	Accepted, Rejected int
	Errors             []BulkError
	Unprocessed        int
}
type ValidationError struct{ Err error }

func (e *ValidationError) Error() string { return e.Err.Error() }
func (e *ValidationError) Unwrap() error { return e.Err }

var ErrBudgetExceeded = errors.New("budget exceeded")

const DefaultBulkWorkers = 4
const MaxBulkWorkers = 32

type Service interface {
	SetBudget(context.Context, Budget) error
	ListBudgets(context.Context) ([]Budget, error)
	AddTransaction(context.Context, Transaction) (Transaction, error)
	ListTransactions(context.Context) ([]Transaction, error)
	GetReportSummary(context.Context, string, string) (ReportSummary, error)
	ImportTransactions(context.Context, []Transaction, int) (BulkResult, error)
}
