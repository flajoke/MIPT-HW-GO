package identity

import "context"

type key struct{}

func WithUser(ctx context.Context, id int64) context.Context {
	return context.WithValue(ctx, key{}, id)
}
func User(ctx context.Context) int64 { id, _ := ctx.Value(key{}).(int64); return id }
