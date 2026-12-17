package cache

import (
	"cashcraft/internal/ledger"
	"context"
	"errors"
	"github.com/redis/go-redis/v9"
	"log"
	"time"
)

type Redis struct{ Client *redis.Client }

func New(addr, password string, db int, timeout time.Duration) *Redis {
	if timeout <= 0 {
		timeout = ledger.DefaultCacheTimeout
	}
	c := redis.NewClient(&redis.Options{
		Addr: addr, Password: password, DB: db,
		DialTimeout: timeout, ReadTimeout: timeout, WriteTimeout: timeout, PoolTimeout: timeout,
		MaxRetries: -1, DialerRetries: 1, ContextTimeoutEnabled: true,
		OnConnect: func(context.Context, *redis.Conn) error {
			log.Printf("Redis connected addr=%s db=%d", addr, db)
			return nil
		},
	})
	// The first command connects; later commands also recover after an outage.
	return &Redis{c}
}
func (r *Redis) Get(ctx context.Context, key string) ([]byte, error) {
	value, err := r.Client.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, ledger.ErrCacheMiss
	}
	return value, err
}
func (r *Redis) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return r.Client.Set(ctx, key, value, ttl).Err()
}
