// Package ledger exposes the application factory for local tools and tests.
package ledger

import (
	"context"
	"homework-12/ledger/internal/app"
	"homework-12/ledger/internal/domain"
	"homework-12/ledger/internal/service"
)

// Public aliases retain compatibility with earlier local integration tests.
// Gateway now uses its own generated protobuf package and gRPC client.
type Transaction = domain.Transaction
type Budget = domain.Budget
type ReportSummary = domain.ReportSummary
type CategorySummary = domain.CategorySummary
type ValidationError = domain.ValidationError
type BulkResult = domain.BulkResult
type BulkError = domain.BulkError
type Service = service.Service

const DefaultBulkWorkers = service.DefaultBulkWorkers
const MaxBulkWorkers = service.MaxBulkWorkers

var ErrBudgetExceeded = domain.ErrBudgetExceeded

func Open(ctx context.Context) (Service, func() error, error) { return app.Open(ctx) }
