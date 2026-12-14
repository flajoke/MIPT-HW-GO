package pg

import (
	"cashcraft/internal/auth"
	"cashcraft/internal/domain"
	"context"
	"database/sql"
	"errors"
	"github.com/jackc/pgx/v5/pgconn"
)

type Postgres struct{ db *sql.DB }

func New(db *sql.DB) *Postgres { return &Postgres{db} }
func (p *Postgres) Create(ctx context.Context, email, hash string) (auth.User, error) {
	u := auth.User{Email: email}
	e := p.db.QueryRowContext(ctx, "INSERT INTO users(email,password_hash) VALUES($1,$2) RETURNING id", email, hash).Scan(&u.ID)
	var pe *pgconn.PgError
	if errors.As(e, &pe) && pe.Code == "23505" {
		return u, domain.ErrConflict
	}
	return u, e
}
func (p *Postgres) Find(ctx context.Context, email string) (auth.User, string, error) {
	var u auth.User
	var hash string
	e := p.db.QueryRowContext(ctx, "SELECT id,email,password_hash FROM users WHERE email=$1", email).Scan(&u.ID, &u.Email, &hash)
	if e == sql.ErrNoRows {
		e = domain.ErrNotFound
	}
	return u, hash, e
}
