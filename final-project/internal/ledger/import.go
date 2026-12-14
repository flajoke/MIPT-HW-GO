package ledger

import (
	"bytes"
	"cashcraft/internal/domain"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
)

const MaxImportRows = 10000

// Bulk uses bounded workers. A collector alone owns counters and the error slice.
// Successful records commit independently. The caller receives a partial summary on cancellation.
func (s *Service) Bulk(ctx context.Context, items []domain.Transaction, workers int) (domain.ImportResult, error) {
	out := domain.ImportResult{Errors: []domain.RowError{}}
	if _, e := user(ctx); e != nil {
		return out, e
	}
	if workers < 1 || workers > 32 {
		return out, domain.Invalid("workers must be between 1 and 32")
	}
	if len(items) > MaxImportRows {
		return out, domain.Invalid("maximum 10000 import rows")
	}
	type task struct {
		index int
		value domain.Transaction
	}
	type result struct {
		index int
		err   error
	}
	jobs := make(chan task)
	results := make(chan result, workers)
	var wg sync.WaitGroup
	for n := 0; n < workers; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				if ctx.Err() != nil {
					return
				}
				_, e := s.AddTransaction(ctx, j.value)
				results <- result{j.index, e}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for i, v := range items {
			select {
			case <-ctx.Done():
				return
			case jobs <- task{i, v}:
			}
		}
	}()
	go func() { wg.Wait(); close(results) }()
	for r := range results {
		if r.err == nil {
			out.Accepted++
		} else if errors.Is(r.err, context.Canceled) || errors.Is(r.err, context.DeadlineExceeded) {
			continue
		} else {
			out.Rejected++
			msg := "internal server error"
			if errors.Is(r.err, domain.ErrValidation) || errors.Is(r.err, domain.ErrBudgetExceeded) {
				msg = r.err.Error()
			}
			out.Errors = append(out.Errors, domain.RowError{Index: r.index, Error: msg})
		}
	}
	out.Unprocessed = len(items) - out.Accepted - out.Rejected
	sort.Slice(out.Errors, func(i, j int) bool { return out.Errors[i].Index < out.Errors[j].Index })
	return out, ctx.Err()
}
func (s *Service) ImportCSV(ctx context.Context, data []byte, workers int) (domain.ImportResult, error) {
	empty := domain.ImportResult{Errors: []domain.RowError{}}
	if len(data) > 5<<20 {
		return empty, domain.Invalid("CSV exceeds 5 MiB")
	}
	raw := strings.TrimPrefix(string(data), "\ufeff")
	reader := csv.NewReader(strings.NewReader(raw))
	reader.FieldsPerRecord = -1
	if line := strings.SplitN(raw, "\n", 2)[0]; strings.Count(line, ";") > strings.Count(line, ",") {
		reader.Comma = ';'
	}
	header, e := reader.Read()
	if e != nil {
		return empty, domain.Invalid("CSV header is required")
	}
	required := []string{"amount", "category", "description", "date"}
	if len(header) != 4 {
		return empty, domain.Invalid("CSV header must be amount,category,description,date")
	}
	for i, v := range required {
		if strings.TrimSpace(header[i]) != v {
			return empty, domain.Invalid("CSV header must be amount,category,description,date")
		}
	}
	items := []domain.Transaction{}
	indices := []int{}
	parsing := []domain.RowError{}
	row := 1
	for {
		if e = ctx.Err(); e != nil {
			empty.Unprocessed = len(items)
			return empty, e
		}
		record, readErr := reader.Read()
		if readErr == io.EOF {
			break
		}
		row++
		if row-1 > MaxImportRows {
			return empty, domain.Invalid("maximum 10000 CSV records")
		}
		if readErr != nil {
			parsing = append(parsing, domain.RowError{Index: row, Error: "invalid CSV record"})
			continue
		}
		if len(record) != 4 {
			parsing = append(parsing, domain.RowError{Index: row, Error: "expected 4 CSV columns"})
			continue
		}
		amount, err := domain.ParseMoney(strings.TrimSpace(record[0]))
		if err != nil {
			parsing = append(parsing, domain.RowError{Index: row, Error: err.Error()})
			continue
		}
		items = append(items, domain.Transaction{Amount: amount, Category: strings.TrimSpace(record[1]), Description: record[2], Date: strings.TrimSpace(record[3])})
		indices = append(indices, row)
	}
	out, e := s.Bulk(ctx, items, workers)
	if e != nil && !errors.Is(e, context.Canceled) && !errors.Is(e, context.DeadlineExceeded) {
		return out, e
	}
	for i := range out.Errors {
		out.Errors[i].Index = indices[out.Errors[i].Index]
	}
	out.Errors = append(out.Errors, parsing...)
	out.Rejected += len(parsing)
	sort.Slice(out.Errors, func(i, j int) bool { return out.Errors[i].Index < out.Errors[j].Index })
	return out, e
}

// Protect text cells from spreadsheet formula execution on export.
func safeCell(s string) string {
	trimmed := strings.TrimLeft(s, " \t\r\n")
	if len(trimmed) > 0 && strings.ContainsRune("=+-@", rune(trimmed[0])) {
		return "'" + s
	}
	return s
}
func (s *Service) ExportCSV(ctx context.Context) ([]byte, error) {
	items, e := s.ListTransactions(ctx)
	if e != nil {
		return nil, e
	}
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	if e = w.Write([]string{"amount", "category", "description", "date"}); e != nil {
		return nil, e
	}
	for _, t := range items {
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		if e = w.Write([]string{t.Amount.String(), safeCell(t.Category), safeCell(t.Description), t.Date}); e != nil {
			return nil, fmt.Errorf("write CSV: %w", e)
		}
	}
	w.Flush()
	return b.Bytes(), w.Error()
}
