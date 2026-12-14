package auth

import (
	"cashcraft/internal/domain"
	"cashcraft/internal/token"
	"context"
	"errors"
	"testing"
	"time"
)

type memory struct {
	u    User
	hash string
}

func (m *memory) Create(_ context.Context, email, hash string) (User, error) {
	if m.u.ID != 0 {
		return User{}, domain.ErrConflict
	}
	m.u = User{1, email}
	m.hash = hash
	return m.u, nil
}
func (m *memory) Find(_ context.Context, email string) (User, string, error) {
	if m.u.Email != email {
		return User{}, "", domain.ErrNotFound
	}
	return m.u, m.hash, nil
}
func TestRegisterLogin(t *testing.T) {
	repo := &memory{}
	tokens, _ := token.New("test-secret-with-more-than-32-characters", time.Hour)
	s, e := New(repo, tokens, 4)
	if e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	u, e := s.Register(ctx, " USER@EXAMPLE.COM ", "Password123")
	if e != nil || u.Email != "user@example.com" || repo.hash == "Password123" {
		t.Fatal(u, e)
	}
	if _, e = s.Register(ctx, "user@example.com", "Password123"); !errors.Is(e, domain.ErrConflict) {
		t.Fatal(e)
	}
	raw, _, e := s.Login(ctx, "user@example.com", "Password123")
	if e != nil {
		t.Fatal(e)
	}
	if id, e := tokens.Verify(raw); e != nil || id != 1 {
		t.Fatal(id, e)
	}
	for _, c := range [][2]string{{"user@example.com", "wrongpass"}, {"missing@example.com", "Password123"}, {"bad", "short"}} {
		if _, _, e = s.Login(ctx, c[0], c[1]); !errors.Is(e, domain.ErrUnauthorized) {
			t.Fatal(e)
		}
	}
	if _, e = s.Register(ctx, "bad", "Password123"); !errors.Is(e, domain.ErrValidation) {
		t.Fatal(e)
	}
}
