package token

import (
	"github.com/golang-jwt/jwt/v5"
	"testing"
	"time"
)

const secret = "test-secret-at-least-thirty-two-bytes-long"

func TestJWT(t *testing.T) {
	m, e := New(secret, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	raw, ttl, e := m.Issue(42)
	if e != nil || ttl != 3600 {
		t.Fatal(ttl, e)
	}
	if id, e := m.Verify(raw); e != nil || id != 42 {
		t.Fatal(id, e)
	}
	other, _ := New(secret+"other", time.Hour)
	if _, e := other.Verify(raw); e == nil {
		t.Fatal("wrong signature accepted")
	}
	if _, e := m.Verify("garbage"); e == nil {
		t.Fatal("bad token accepted")
	}
	for _, tt := range []struct {
		name   string
		claims jwt.RegisteredClaims
		method jwt.SigningMethod
	}{{"expired", jwt.RegisteredClaims{Subject: "42", Issuer: Issuer, Audience: jwt.ClaimStrings{Audience}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Minute))}, jwt.SigningMethodHS256}, {"missing expiry", jwt.RegisteredClaims{Subject: "42", Issuer: Issuer, Audience: jwt.ClaimStrings{Audience}}, jwt.SigningMethodHS256}, {"wrong issuer", jwt.RegisteredClaims{Subject: "42", Issuer: "evil", Audience: jwt.ClaimStrings{Audience}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}, jwt.SigningMethodHS256}, {"wrong algorithm", jwt.RegisteredClaims{Subject: "42", Issuer: Issuer, Audience: jwt.ClaimStrings{Audience}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}, jwt.SigningMethodHS384}} {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := jwt.NewWithClaims(tt.method, tt.claims).SignedString([]byte(secret))
			if _, e := m.Verify(s); e == nil {
				t.Fatal("accepted invalid JWT")
			}
		})
	}
	if _, e := New("short", time.Hour); e == nil {
		t.Fatal("short secret")
	}
}
