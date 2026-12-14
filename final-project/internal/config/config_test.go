package config

import (
	"net/url"
	"testing"
	"time"
)

func TestConfiguration(t *testing.T) {
	t.Setenv("TEST_INT", "-1")
	if _, e := Int("TEST_INT", 0); e == nil {
		t.Fatal("negative")
	}
	t.Setenv("TEST_DURATION", "0s")
	if _, e := Duration("TEST_DURATION", time.Second); e == nil {
		t.Fatal("zero")
	}
	t.Setenv("DATABASE_URL", "")
	t.Setenv("DB_PASSWORD", "a@b/c:?#")
	u, e := url.Parse(DatabaseURL())
	if e != nil {
		t.Fatal(e)
	}
	p, _ := u.User.Password()
	if p != "a@b/c:?#" {
		t.Fatal(p)
	}
}
