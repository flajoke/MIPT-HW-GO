package rpc

import (
	pb "cashcraft/gen/cashcraft/v1"
	"cashcraft/internal/domain"
	"cashcraft/internal/ledger"
	"context"
)

type Ledger struct {
	pb.UnimplementedLedgerServiceServer
	Service *ledger.Service
}

func FromTransaction(t *pb.Transaction) domain.Transaction {
	return domain.Transaction{ID: t.GetId(), Amount: domain.Money(t.GetAmountCents()), Category: t.GetCategory(), Description: t.GetDescription(), Date: t.GetDate()}
}
func ToTransaction(t domain.Transaction) *pb.Transaction {
	return &pb.Transaction{Id: t.ID, AmountCents: int64(t.Amount), Category: t.Category, Description: t.Description, Date: t.Date}
}
func (s *Ledger) SetBudget(ctx context.Context, in *pb.Budget) (*pb.Budget, error) {
	e := s.Service.SetBudget(ctx, domain.Budget{Category: in.Category, Limit: domain.Money(in.LimitCents)})
	if e != nil {
		return nil, Error(e)
	}
	return in, nil
}
func (s *Ledger) ListBudgets(ctx context.Context, _ *pb.Empty) (*pb.Budgets, error) {
	items, e := s.Service.ListBudgets(ctx)
	if e != nil {
		return nil, Error(e)
	}
	out := &pb.Budgets{}
	for _, b := range items {
		out.Items = append(out.Items, &pb.Budget{Category: b.Category, LimitCents: int64(b.Limit)})
	}
	return out, nil
}
func (s *Ledger) AddTransaction(ctx context.Context, in *pb.Transaction) (*pb.Transaction, error) {
	t, e := s.Service.AddTransaction(ctx, FromTransaction(in))
	if e != nil {
		return nil, Error(e)
	}
	return ToTransaction(t), nil
}
func (s *Ledger) ListTransactions(ctx context.Context, _ *pb.Empty) (*pb.Transactions, error) {
	items, e := s.Service.ListTransactions(ctx)
	if e != nil {
		return nil, Error(e)
	}
	out := &pb.Transactions{}
	for _, t := range items {
		out.Items = append(out.Items, ToTransaction(t))
	}
	return out, nil
}
func (s *Ledger) GetReportSummary(ctx context.Context, in *pb.Period) (*pb.Report, error) {
	r, e := s.Service.Report(ctx, in.From, in.To)
	if e != nil {
		return nil, Error(e)
	}
	out := &pb.Report{From: r.From, To: r.To, TotalCents: int64(r.Total)}
	for _, c := range r.Categories {
		item := &pb.CategorySummary{Category: c.Category, AmountCents: int64(c.Amount)}
		if c.Limit != nil {
			item.HasBudget = true
			item.LimitCents = int64(*c.Limit)
			item.UsedPercent = *c.UsedPercent
		}
		out.Categories = append(out.Categories, item)
	}
	return out, nil
}
func (s *Ledger) ExportCSV(ctx context.Context, _ *pb.Empty) (*pb.CSVFile, error) {
	b, e := s.Service.ExportCSV(ctx)
	if e != nil {
		return nil, Error(e)
	}
	return &pb.CSVFile{Data: b}, nil
}
func ToImport(r domain.ImportResult) *pb.ImportResult {
	out := &pb.ImportResult{Accepted: int32(r.Accepted), Rejected: int32(r.Rejected), Unprocessed: int32(r.Unprocessed)}
	for _, e := range r.Errors {
		out.Errors = append(out.Errors, &pb.RowError{Index: int32(e.Index), Error: e.Error})
	}
	return out
}
func (s *Ledger) ImportCSV(ctx context.Context, in *pb.CSVFile) (*pb.ImportResult, error) {
	r, e := s.Service.ImportCSV(ctx, in.Data, int(in.Workers))
	if e != nil {
		return nil, Error(e)
	}
	return ToImport(r), nil
}
func (s *Ledger) BulkImport(ctx context.Context, in *pb.BulkRequest) (*pb.ImportResult, error) {
	items := make([]domain.Transaction, 0, len(in.Items))
	for _, t := range in.Items {
		items = append(items, FromTransaction(t))
	}
	r, e := s.Service.Bulk(ctx, items, int(in.Workers))
	if e != nil {
		return nil, Error(e)
	}
	return ToImport(r), nil
}
