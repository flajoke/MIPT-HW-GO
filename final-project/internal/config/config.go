package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"time"
)

func String(key, fallback string) string {
	if s := os.Getenv(key); s != "" {
		return s
	}
	return fallback
}
func Int(key string, fallback int) (int, error) {
	s := os.Getenv(key)
	if s == "" {
		return fallback, nil
	}
	n, e := strconv.Atoi(s)
	if e != nil || n < 0 {
		return 0, fmt.Errorf("%s must be a non-negative integer", key)
	}
	return n, nil
}
func Duration(key string, fallback time.Duration) (time.Duration, error) {
	s := os.Getenv(key)
	if s == "" {
		return fallback, nil
	}
	d, e := time.ParseDuration(s)
	if e != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration", key)
	}
	return d, nil
}
func DatabaseURL() string {
	if raw := os.Getenv("DATABASE_URL"); raw != "" {
		return raw
	}
	u := url.URL{Scheme: "postgres", User: url.UserPassword(String("DB_USER", "cashcraft"), String("DB_PASSWORD", "cashcraft")), Host: net.JoinHostPort(String("DB_HOST", "localhost"), String("DB_PORT", "15432")), Path: "/" + String("DB_NAME", "cashcraft")}
	q := u.Query()
	q.Set("sslmode", String("DB_SSLMODE", "disable"))
	u.RawQuery = q.Encode()
	return u.String()
}
