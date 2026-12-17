package pg

import (
	"cashcraft/internal/domain"
	"context"
	"database/sql"
	"fmt"
)

type Postgres struct{ db *sql.DB }

func New(db *sql.DB) *Postgres { return &Postgres{db} }

func (p *Postgres) Version(ctx context.Context, user int64) (int64, error) {
	var version int64
	err := p.db.QueryRowContext(ctx, `SELECT COALESCE(
		(SELECT version FROM user_cache_versions WHERE user_id=$1), 0)`, user).Scan(&version)
	return version, err
}

func bumpVersion(ctx context.Context, tx *sql.Tx, user int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO user_cache_versions(user_id,version) VALUES($1,1)
		ON CONFLICT(user_id) DO UPDATE SET version=user_cache_versions.version+1`, user)
	return err
}
func lock(ctx context.Context, tx *sql.Tx, user int64, category string) error {
	// Locks also exist when no budget row has been created yet.
	_, e := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", fmt.Sprintf("%d:%s", user, category))
	return e
}
func (p *Postgres) SetBudget(ctx context.Context, user int64, b domain.Budget) error {
	tx, e := p.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = lock(ctx, tx, user, b.Category); e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO budgets(user_id,category,limit_cents) VALUES($1,$2,$3) ON CONFLICT(user_id,category) DO UPDATE SET limit_cents=EXCLUDED.limit_cents`, user, b.Category, int64(b.Limit))
	if e != nil {
		return e
	}
	if e = bumpVersion(ctx, tx, user); e != nil {
		return e
	}
	return tx.Commit()
}
func (p *Postgres) ListBudgets(ctx context.Context, user int64) ([]domain.Budget, error) {
	rows, e := p.db.QueryContext(ctx, "SELECT category,limit_cents FROM budgets WHERE user_id=$1 ORDER BY category", user)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []domain.Budget{}
	for rows.Next() {
		var b domain.Budget
		if e = rows.Scan(&b.Category, &b.Limit); e != nil {
			return nil, e
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
func (p *Postgres) AddTransaction(ctx context.Context, user int64, t domain.Transaction) (domain.Transaction, error) {
	tx, e := p.db.BeginTx(ctx, nil)
	if e != nil {
		return t, e
	}
	defer tx.Rollback()
	if e = lock(ctx, tx, user, t.Category); e != nil {
		return t, e
	}
	var limit domain.Money
	e = tx.QueryRowContext(ctx, "SELECT limit_cents FROM budgets WHERE user_id=$1 AND category=$2", user, t.Category).Scan(&limit)
	if e != nil && e != sql.ErrNoRows {
		return t, e
	}
	if e == nil {
		var spent domain.Money
		if e = tx.QueryRowContext(ctx, "SELECT COALESCE(SUM(amount_cents),0) FROM transactions WHERE user_id=$1 AND category=$2", user, t.Category).Scan(&spent); e != nil {
			return t, e
		}
		if !domain.Allowed(spent, t.Amount, limit) {
			return t, domain.ErrBudgetExceeded
		}
	}
	e = tx.QueryRowContext(ctx, "INSERT INTO transactions(user_id,amount_cents,category,description,date) VALUES($1,$2,$3,$4,$5) RETURNING id", user, int64(t.Amount), t.Category, t.Description, t.Date).Scan(&t.ID)
	if e != nil {
		return t, e
	}
	if e = bumpVersion(ctx, tx, user); e != nil {
		return t, e
	}
	return t, tx.Commit()
}
func (p *Postgres) ListTransactions(ctx context.Context, user int64) ([]domain.Transaction, error) {
	rows, e := p.db.QueryContext(ctx, "SELECT id,amount_cents,category,description,to_char(date,'YYYY-MM-DD') FROM transactions WHERE user_id=$1 ORDER BY date,id", user)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []domain.Transaction{}
	for rows.Next() {
		var t domain.Transaction
		if e = rows.Scan(&t.ID, &t.Amount, &t.Category, &t.Description, &t.Date); e != nil {
			return nil, e
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
func (p *Postgres) Summary(ctx context.Context, user int64, from, to string) (domain.Report, error) {
	out := domain.Report{From: from, To: to, Categories: []domain.CategorySummary{}}
	// A single SQL statement gives a consistent snapshot for amounts and limits.
	rows, e := p.db.QueryContext(ctx, `WITH spent AS (
 SELECT category,SUM(amount_cents)::bigint AS amount FROM transactions
 WHERE user_id=$1 AND date BETWEEN $2::date AND $3::date GROUP BY category
 ), categories AS (SELECT category FROM spent UNION SELECT category FROM budgets WHERE user_id=$1)
 SELECT c.category,COALESCE(s.amount,0),b.limit_cents FROM categories c
 LEFT JOIN spent s ON s.category=c.category
 LEFT JOIN budgets b ON b.category=c.category AND b.user_id=$1 ORDER BY c.category`, user, from, to)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	for rows.Next() {
		var c domain.CategorySummary
		var limit sql.NullInt64
		if e = rows.Scan(&c.Category, &c.Amount, &limit); e != nil {
			return out, e
		}
		if limit.Valid {
			l := domain.Money(limit.Int64)
			percent := float64(c.Amount) * 100 / float64(l)
			c.Limit = &l
			c.UsedPercent = &percent
		}
		if c.Amount > domain.Money(9223372036854775807)-out.Total {
			return out, fmt.Errorf("report total overflow")
		}
		out.Total += c.Amount
		out.Categories = append(out.Categories, c)
	}
	return out, rows.Err()
}
