package cache

import (
	"context"
	"fmt"
	"github.com/redis/go-redis/v9"
	"log"
	"time"
)

type Redis struct{ Client *redis.Client }

func Open(ctx context.Context, addr, password string, db int) (*Redis, error) {
	c := redis.NewClient(&redis.Options{Addr: addr, Password: password, DB: db, DialTimeout: time.Second, ReadTimeout: time.Second, WriteTimeout: time.Second, MaxRetries: -1, ContextTimeoutEnabled: true})
	if e := c.Ping(ctx).Err(); e != nil {
		c.Close()
		return nil, e
	}
	log.Printf("Redis connected addr=%s db=%d", addr, db)
	return &Redis{c}, nil
}
func (r *Redis) Get(ctx context.Context, key string) ([]byte, error) {
	return r.Client.Get(ctx, key).Bytes()
}
func (r *Redis) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return r.Client.Set(ctx, key, value, ttl).Err()
}
func versionKey(user int64) string { return fmt.Sprintf("user:%d:version", user) }
func (r *Redis) Version(ctx context.Context, user int64) (int64, error) {
	v, e := r.Client.Get(ctx, versionKey(user)).Int64()
	if e == redis.Nil {
		return 0, nil
	}
	return v, e
}
func (r *Redis) Bump(ctx context.Context, user int64) error {
	return r.Client.Incr(ctx, versionKey(user)).Err()
}
