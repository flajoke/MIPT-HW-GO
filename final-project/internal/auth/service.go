package auth

import (
	"cashcraft/internal/domain"
	"context"
	"errors"
	"golang.org/x/crypto/bcrypt"
	"net/mail"
	"strings"
)

type User struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
}
type Repository interface {
	Create(context.Context, string, string) (User, error)
	Find(context.Context, string) (User, string, error)
}
type TokenIssuer interface {
	Issue(int64) (string, int64, error)
}
type Service struct {
	repo   Repository
	tokens TokenIssuer
	cost   int
	dummy  []byte
}

func New(repo Repository, tokens TokenIssuer, cost int) (*Service, error) {
	dummy, e := bcrypt.GenerateFromPassword([]byte("dummy-password-for-unknown-user"), cost)
	if e != nil {
		return nil, e
	}
	return &Service{repo, tokens, cost, dummy}, nil
}
func credentials(email, password string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	a, e := mail.ParseAddress(email)
	if e != nil || a.Address != email || len(email) > 254 {
		return "", domain.Invalid("valid email is required")
	}
	if len(password) < 8 || len(password) > 72 {
		return "", domain.Invalid("password must contain 8..72 bytes")
	}
	return email, nil
}
func (s *Service) Register(ctx context.Context, email, password string) (User, error) {
	email, e := credentials(email, password)
	if e != nil {
		return User{}, e
	}
	hash, e := bcrypt.GenerateFromPassword([]byte(password), s.cost)
	if e != nil {
		return User{}, e
	}
	if e = ctx.Err(); e != nil {
		return User{}, e
	}
	return s.repo.Create(ctx, email, string(hash))
}
func (s *Service) Login(ctx context.Context, email, password string) (string, int64, error) {
	email, e := credentials(email, password)
	if e != nil {
		return "", 0, domain.ErrUnauthorized
	}
	u, hash, e := s.repo.Find(ctx, email)
	if errors.Is(e, domain.ErrNotFound) {
		_ = bcrypt.CompareHashAndPassword(s.dummy, []byte(password))
		return "", 0, domain.ErrUnauthorized
	}
	if e != nil {
		return "", 0, e
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return "", 0, domain.ErrUnauthorized
	}
	return s.tokens.Issue(u.ID)
}
