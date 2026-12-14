package token

import (
	"fmt"
	"github.com/golang-jwt/jwt/v5"
	"strconv"
	"time"
)

const Issuer = "cashcraft-auth"
const Audience = "cashcraft-api"

type Manager struct {
	secret []byte
	ttl    time.Duration
}

func New(secret string, ttl time.Duration) (*Manager, error) {
	if len(secret) < 32 {
		return nil, fmt.Errorf("JWT_SECRET must contain at least 32 bytes")
	}
	if ttl <= 0 {
		return nil, fmt.Errorf("JWT_TTL must be positive")
	}
	return &Manager{[]byte(secret), ttl}, nil
}
func (m *Manager) Issue(id int64) (string, int64, error) {
	now := time.Now()
	c := jwt.RegisteredClaims{Issuer: Issuer, Audience: jwt.ClaimStrings{Audience}, Subject: strconv.FormatInt(id, 10), IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(m.ttl))}
	s, e := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(m.secret)
	return s, int64(m.ttl.Seconds()), e
}
func (m *Manager) Verify(raw string) (int64, error) {
	c := &jwt.RegisteredClaims{}
	t, e := jwt.ParseWithClaims(raw, c, func(t *jwt.Token) (any, error) { return m.secret, nil }, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired(), jwt.WithIssuer(Issuer), jwt.WithAudience(Audience), jwt.WithIssuedAt())
	if e != nil || !t.Valid {
		return 0, fmt.Errorf("invalid or expired token")
	}
	id, e := strconv.ParseInt(c.Subject, 10, 64)
	if e != nil || id <= 0 {
		return 0, fmt.Errorf("invalid subject")
	}
	return id, nil
}
